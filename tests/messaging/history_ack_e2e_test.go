package messaging_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
)

func TestPhase6MissedACKsRecoveredThroughStringIDHistory(t *testing.T) {
	gateway := os.Getenv("RELAYIM_TEST_GATEWAY_URL")
	if os.Getenv("RELAYIM_TEST_PHASE6") == "" || gateway == "" {
		t.Skip("full messaging E2E environment is not set")
	}
	tokenA, tokenB := os.Getenv("RELAYIM_TEST_TOKEN_A"), os.Getenv("RELAYIM_TEST_TOKEN_B")
	sessionID := os.Getenv("RELAYIM_TEST_SINGLE_SESSION")
	a := dialStringIDs(t, os.Getenv("RELAYIM_TEST_WS_A"), tokenA)
	defer a.Close()
	b := dialStringIDs(t, os.Getenv("RELAYIM_TEST_WS_B"), tokenB)
	defer b.Close()
	previousID := sendStringIDMessage(t, a, b, sessionID, "history-ack-previous")
	messageID := sendStringIDMessage(t, a, b, sessionID, "history-ack-recovery")
	_ = a.Close()
	waitOfflineRoute(t, requiredInt64(t, "RELAYIM_TEST_USER_A"))
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil || id <= 1<<53 {
		t.Fatalf("expected a Snowflake ID outside JavaScript's safe range: %q", messageID)
	}
	waitStored(t, []int64{id})
	for _, kind := range []string{"deliver_ack", "read_ack"} {
		sendReceiptAndWait(t, b, kind, sessionID, messageID)
	}
	a = dialStringIDs(t, os.Getenv("RELAYIM_TEST_WS_A"), tokenA)
	defer a.Close()
	page := readHistory(t, gateway, tokenA, sessionID, "2099-01-01T00:00:00Z", "9223372036854775807")
	if len(page) != 1 || page[0].ID != messageID || !page[0].Delivered || !page[0].Read || page[0].DeliveredAt == nil {
		t.Fatalf("restored history=%+v", page)
	}
	next := readHistory(t, gateway, tokenA, sessionID, page[0].Created.Format(time.RFC3339Nano), page[0].ID)
	if len(next) != 1 || next[0].ID != previousID {
		t.Fatalf("next page=%+v", next)
	}
}

func sendStringIDMessage(t *testing.T, a, b *websocket.Conn, sessionID, clientID string) string {
	t.Helper()
	if err := a.WriteJSON(map[string]any{
		"clientMessageId": clientID, "receiverId": os.Getenv("RELAYIM_TEST_USER_B"),
		"sessionId": sessionID, "sessionType": 0, "type": 1, "content": "recover persisted ACKs",
	}); err != nil {
		t.Fatal(err)
	}
	var accepted struct {
		Success bool   `json:"success"`
		ID      string `json:"messageId"`
	}
	_ = a.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := a.ReadJSON(&accepted); err != nil || !accepted.Success || accepted.ID == "" {
		t.Fatalf("send ACK=%+v err=%v", accepted, err)
	}
	var delivery struct {
		Payload struct {
			ID        string `json:"messageId"`
			SessionID string `json:"sessionId"`
		} `json:"payload"`
	}
	_ = b.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := b.ReadJSON(&delivery); err != nil || delivery.Payload.ID != accepted.ID || delivery.Payload.SessionID != sessionID {
		t.Fatalf("delivery=%+v accepted=%+v err=%v", delivery, accepted, err)
	}
	return accepted.ID
}

func dialStringIDs(t *testing.T, uri, token string) *websocket.Conn {
	t.Helper()
	dialer := *websocket.DefaultDialer
	dialer.Subprotocols = []string{wireid.WebSocketProtocol}
	headers := http.Header{"Origin": {os.Getenv("RELAYIM_TEST_WS_ORIGIN")}, "Authorization": {"Bearer " + token}}
	conn, _, err := dialer.Dial(uri, headers)
	if err != nil {
		t.Fatal(err)
	}
	if conn.Subprotocol() != wireid.WebSocketProtocol {
		_ = conn.Close()
		t.Fatal("server did not negotiate the string-ID protocol")
	}
	return conn
}

func sendReceiptAndWait(t *testing.T, conn *websocket.Conn, kind, sessionID, messageID string) {
	t.Helper()
	if err := conn.WriteJSON(map[string]string{"type": kind, "sessionId": sessionID, "messageId": messageID}); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var frame struct {
			Type    string `json:"type"`
			ID      string `json:"messageId"`
			Success bool   `json:"success"`
			Code    string `json:"code"`
		}
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatal(err)
		}
		if frame.Type == kind+"_ack" || frame.Type == kind+"_result" {
			if !frame.Success || frame.ID != messageID {
				t.Fatalf("receipt rejected: %+v", frame)
			}
		}
		if frame.Type == kind+"_result" {
			return
		}
	}
}

type historyMessage struct {
	ID          string     `json:"messageId"`
	Created     time.Time  `json:"createdTime"`
	Delivered   bool       `json:"delivered"`
	Read        bool       `json:"read"`
	DeliveredAt *time.Time `json:"deliveredAt"`
}

func readHistory(t *testing.T, gateway, token, sessionID, beforeTime, beforeID string) []historyMessage {
	t.Helper()
	body, err := json.Marshal(map[string]any{"sessionId": sessionID, "beforeCreatedTime": beforeTime, "beforeMessageId": beforeID, "limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, gateway+"/api/offline/historical/messages?idFormat=string", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var page struct {
		Code int              `json:"code"`
		Data []historyMessage `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&page); err != nil || response.StatusCode != http.StatusOK || page.Code != 0 {
		t.Fatalf("History response status=%d code=%d err=%v", response.StatusCode, page.Code, err)
	}
	return page.Data
}
