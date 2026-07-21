package realtime_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jiawei-wang-dev/relayim-go/service/realtime"
	redis "github.com/redis/go-redis/v9"
)

func TestPhase5WebSocketLifecycle(t *testing.T) {
	wsURL := os.Getenv("RELAYIM_TEST_WS_URL")
	token := os.Getenv("RELAYIM_TEST_ACCESS_TOKEN")
	if wsURL == "" || token == "" {
		t.Skip("phase-5 integration environment is not set")
	}
	userID := requiredInt64(t, "RELAYIM_TEST_USER_ID")
	friendID := requiredInt64(t, "RELAYIM_TEST_FRIEND_ID")
	singleID := requiredInt64(t, "RELAYIM_TEST_SINGLE_SESSION_ID")
	groupID := requiredInt64(t, "RELAYIM_TEST_GROUP_SESSION_ID")
	headers := http.Header{"Origin": []string{os.Getenv("RELAYIM_TEST_WS_ORIGIN")}, "Authorization": []string{"Bearer " + token}}
	if _, response, _ := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": headers["Origin"]}); response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status: %v", response)
	}
	badOrigin := headers.Clone()
	badOrigin.Set("Origin", "https://evil.example")
	if _, response, _ := websocket.DefaultDialer.Dial(wsURL, badOrigin); response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin status: %v", response)
	}
	first, _, err := websocket.DefaultDialer.Dial(wsURL+"?userId=999", headers)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("RELAYIM_REDIS_ADDR"), Password: os.Getenv("RELAYIM_REDIS_PASSWORD")})
	defer client.Close()
	key := os.Getenv("RELAYIM_REDIS_NAMESPACE") + ":ws:user:" + strconv.FormatInt(userID, 10)
	firstID := waitConnectionID(t, client, key)
	second, _, err := websocket.DefaultDialer.Dial(wsURL+"?userId=123", headers)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	secondID := waitDifferentConnectionID(t, client, key, firstID)
	_ = first.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err = first.ReadMessage(); err == nil {
		t.Fatal("replaced connection remained readable")
	}
	_ = first.Close()
	time.Sleep(200 * time.Millisecond)
	if current := waitConnectionID(t, client, key); current != secondID {
		t.Fatalf("old cleanup removed/replaced new route: %q", current)
	}
	assertPublishACK(t, second, map[string]any{"clientMessageId": "single-c1", "senderId": 999, "receiverId": friendID, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "hello"})
	assertPublishACK(t, second, map[string]any{"clientMessageId": "group-c1", "senderId": 999, "sessionId": groupID, "sessionType": 1, "type": 1, "content": "hello group"})
	var pingCount atomic.Int64
	second.SetPingHandler(func(data string) error {
		pingCount.Add(1)
		return second.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
	})
	time.Sleep(2200 * time.Millisecond)
	assertPublishACK(t, second, map[string]any{"clientMessageId": "ping-c1", "receiverId": friendID, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "after ping"})
	if pingCount.Load() == 0 {
		t.Fatal("protocol Ping was not observed")
	}
	if err = second.WriteJSON(map[string]any{"clientMessageId": "bad", "sessionId": groupID, "sessionType": 1}); err != nil {
		t.Fatal(err)
	}
	var invalid map[string]any
	if err = second.ReadJSON(&invalid); err != nil {
		t.Fatal(err)
	}
	if invalid["code"] != "INVALID_MESSAGE" {
		t.Fatalf("unexpected invalid response: %#v", invalid)
	}
	if err = second.WriteMessage(websocket.TextMessage, []byte(strings.Repeat("x", 70_000))); err != nil {
		t.Fatal(err)
	}
	_ = second.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err = second.ReadMessage(); err == nil {
		t.Fatal("oversized message did not close the connection")
	}
	_ = second.Close()
	waitRouteDeleted(t, client, key)

	silentPong, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatal(err)
	}
	silentPong.SetPingHandler(func(string) error { return nil })
	_ = waitConnectionID(t, client, key)
	_ = silentPong.SetReadDeadline(time.Now().Add(7 * time.Second))
	if _, _, err = silentPong.ReadMessage(); err == nil {
		t.Fatal("connection without Pong did not time out")
	}
	_ = silentPong.Close()
	waitRouteDeleted(t, client, key)
}

func waitRouteDeleted(t *testing.T, client *redis.Client, key string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if client.Exists(context.Background(), key).Val() == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("route lease was not compare-deleted after close")
}

func TestPhase5RedisRouteOwnership(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_WS_URL") == "" {
		t.Skip("phase-5 integration environment is not set")
	}
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("RELAYIM_REDIS_ADDR"), Password: os.Getenv("RELAYIM_REDIS_PASSWORD")})
	defer client.Close()
	store, err := realtime.NewRedisRouteStore(client, os.Getenv("RELAYIM_REDIS_NAMESPACE"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ttl := 5 * time.Second
	if err = store.Register(ctx, realtime.RouteLease{UserID: 99991, NodeID: "a", ConnectionID: "old", SessionID: "s", ExpiresAt: time.Now().Add(ttl).UnixMilli()}, ttl); err != nil {
		t.Fatal(err)
	}
	if err = store.Register(ctx, realtime.RouteLease{UserID: 99991, NodeID: "b", ConnectionID: "new", SessionID: "s", ExpiresAt: time.Now().Add(ttl).UnixMilli()}, ttl); err != nil {
		t.Fatal(err)
	}
	if err = store.Renew(ctx, 99991, "old", time.Now().Add(ttl).UnixMilli(), ttl); !errors.Is(err, realtime.ErrRouteOwnershipLost) {
		t.Fatalf("old owner renewed: %v", err)
	}
	if err = store.Delete(ctx, 99991, "old"); err != nil {
		t.Fatal(err)
	}
	key := os.Getenv("RELAYIM_REDIS_NAMESPACE") + ":ws:user:99991"
	if got := client.HGet(ctx, key, "connectionId").Val(); got != "new" {
		t.Fatalf("old owner deleted new route: %q", got)
	}
	if err = store.Delete(ctx, 99991, "new"); err != nil {
		t.Fatal(err)
	}
}

func assertPublishACK(t *testing.T, connection *websocket.Conn, message map[string]any) {
	t.Helper()
	if err := connection.WriteJSON(message); err != nil {
		t.Fatal(err)
	}
	var ack map[string]any
	if err := connection.ReadJSON(&ack); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("RELAYIM_TEST_EXPECT_PUBLISH_SUCCESS") == "true" {
		if ack["success"] != true || ack["messageId"] == nil {
			t.Fatalf("canonical publish was not accepted: %#v", ack)
		}
		return
	}
	if ack["success"] != false || ack["code"] != "PUBLISHER_UNAVAILABLE" {
		t.Fatalf("unavailable publisher response: %#v", ack)
	}
}
func waitConnectionID(t *testing.T, client *redis.Client, key string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		value := client.HGet(context.Background(), key, "connectionId").Val()
		if value != "" {
			return value
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("connection route not registered")
	return ""
}
func waitDifferentConnectionID(t *testing.T, client *redis.Client, key, old string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		value := client.HGet(context.Background(), key, "connectionId").Val()
		if value != "" && value != old {
			return value
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("replacement route not registered")
	return ""
}
func requiredInt64(t *testing.T, name string) int64 {
	t.Helper()
	value, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil || value <= 0 {
		t.Fatalf("%s is invalid", name)
	}
	return value
}
