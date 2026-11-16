package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	redis "github.com/redis/go-redis/v9"
)

type securityHandler struct{ calls atomic.Int64 }

func (h *securityHandler) Handle(context.Context, *Connection, []byte) []byte {
	h.calls.Add(1)
	return []byte(`{"ok":true}`)
}

func TestEstablishedSocketRejectsRevokedSessions(t *testing.T) {
	for _, scenario := range []string{"logout", "password change", "new login", "token rotation", "idle revocation", "access expiry", "jwt expiry"} {
		t.Run(scenario, func(t *testing.T) {
			config := validConfig()
			config.LeaseRenew = 50 * time.Millisecond
			if scenario == "jwt expiry" {
				config.JWT.AccessTTL = 2 * time.Second
				config.JWT.ClockSkew = 0
			}
			tokens, _ := auth.NewManager(config.JWT)
			store := auth.NewMemoryStore()
			pair, _ := tokens.Issue(42)
			ttl := time.Minute
			if scenario == "access expiry" {
				ttl = time.Second
			}
			if err := store.Create(context.Background(), pair.Session, ttl, time.Hour, true); err != nil {
				t.Fatal(err)
			}
			authenticator, _ := NewAuthenticator(tokens, store, false)
			manager := NewChannelManager()
			handler := &securityHandler{}
			server, err := NewServer(config, authenticator, manager, &fakeRoutes{manager: manager}, handler, &sequenceIDs{})
			if err != nil {
				t.Fatal(err)
			}
			httpServer := httptest.NewServer(server.Handler())
			defer httpServer.Close()
			defer server.Shutdown()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(httpServer.URL, "http")+"/ws/chat", http.Header{"Origin": []string{"https://relayim.example"}, "Authorization": []string{"Bearer " + pair.AccessToken}})
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			if err = ws.WriteMessage(websocket.TextMessage, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if _, _, err = ws.ReadMessage(); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "logout", "idle revocation":
				err = store.Revoke(context.Background(), 42, pair.Session.SessionID)
			case "password change":
				err = store.RevokeUser(context.Background(), 42)
			case "new login":
				next, _ := tokens.Issue(42)
				err = store.Create(context.Background(), next.Session, time.Minute, time.Hour, true)
			case "token rotation":
				next, _ := tokens.Rotate(42, pair.Session.SessionID)
				err = store.Rotate(context.Background(), pair.Session.RefreshHash, next.Session, time.Minute, time.Hour)
			case "access expiry":
				time.Sleep(1100 * time.Millisecond)
			case "jwt expiry":
				time.Sleep(time.Until(pair.AccessExpiry) + 100*time.Millisecond)
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "idle revocation" && scenario != "access expiry" && scenario != "jwt expiry" {
				_ = ws.WriteMessage(websocket.TextMessage, []byte(`{}`))
			}
			_ = ws.SetReadDeadline(time.Now().Add(time.Second))
			_, _, err = ws.ReadMessage()
			if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
				t.Fatalf("revoked socket remained usable: %v", err)
			}
			if handler.calls.Load() != 1 {
				t.Fatalf("revoked frame reached handler: %d", handler.calls.Load())
			}
		})
	}
}

func TestFrameLimitsAreSharedPerUserAndSeparateReceipts(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	handler := &securityHandler{}
	one, _ := NewLimitedFrames(client, handler, "limits", 2, 1, time.Second)
	two, _ := NewLimitedFrames(client, handler, "limits", 2, 1, time.Second)
	connection := &Connection{userID: 42}
	one.Handle(context.Background(), connection, []byte(`{"clientMessageId":"1"}`))
	two.Handle(context.Background(), connection, []byte(`{"clientMessageId":"2"}`))
	var response Outbound
	_ = json.Unmarshal(one.Handle(context.Background(), connection, []byte(`{"clientMessageId":"3"}`)), &response)
	if response.Code != "RATE_LIMITED" || response.ClientMessageID != "3" {
		t.Fatalf("limit response: %+v", response)
	}
	one.Handle(context.Background(), connection, []byte(`{"type":"read_ack","sessionId":"7","messageId":"8"}`))
	_ = json.Unmarshal(two.Handle(context.Background(), connection, []byte(`{"type":"read_ack","sessionId":"7","messageId":"8"}`)), &response)
	if response.Type != "read_ack_ack" || response.Code != "RATE_LIMITED" || response.MessageID != 8 {
		t.Fatalf("receipt limit response: %+v", response)
	}
	if handler.calls.Load() != 3 {
		t.Fatalf("handler calls=%d", handler.calls.Load())
	}
	server.FastForward(time.Second)
	one.Handle(context.Background(), connection, []byte(`{}`))
	if handler.calls.Load() != 4 {
		t.Fatal("quota did not recover")
	}
	one.Handle(context.Background(), &Connection{userID: 43}, []byte(`{}`))
	if handler.calls.Load() != 5 {
		t.Fatal("different users share quota")
	}
	var concurrent sync.WaitGroup
	for i := 0; i < 40; i++ {
		concurrent.Add(1)
		go func(i int) {
			defer concurrent.Done()
			limiter := one
			if i%2 == 0 {
				limiter = two
			}
			limiter.Handle(context.Background(), &Connection{userID: 44}, []byte(`{}`))
		}(i)
	}
	concurrent.Wait()
	if handler.calls.Load() != 7 {
		t.Fatalf("concurrent quota exceeded: calls=%d", handler.calls.Load())
	}
	server.Close()
	_ = json.Unmarshal(one.Handle(context.Background(), connection, []byte(`{}`)), &response)
	if response.Code != "DEPENDENCY_UNAVAILABLE" || handler.calls.Load() != 7 {
		t.Fatal("limiter failed open")
	}
}
