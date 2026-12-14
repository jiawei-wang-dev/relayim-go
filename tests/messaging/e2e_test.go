package messaging_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/gorilla/websocket"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	redis "github.com/redis/go-redis/v9"
	kafkago "github.com/segmentio/kafka-go"
)

func TestPhase6MultiNodeDelivery(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_PHASE6") == "" {
		t.Skip("phase-6 integration environment is not set")
	}
	a := dial(t, os.Getenv("RELAYIM_TEST_WS_A"), os.Getenv("RELAYIM_TEST_TOKEN_A"))
	defer a.Close()
	b := dial(t, os.Getenv("RELAYIM_TEST_WS_B"), os.Getenv("RELAYIM_TEST_TOKEN_B"))
	defer b.Close()
	c := dial(t, os.Getenv("RELAYIM_TEST_WS_A"), os.Getenv("RELAYIM_TEST_TOKEN_C"))
	defer c.Close()
	userB := requiredInt64(t, "RELAYIM_TEST_USER_B")
	singleID := requiredInt64(t, "RELAYIM_TEST_SINGLE_SESSION")
	groupID := requiredInt64(t, "RELAYIM_TEST_GROUP_SESSION")

	firstACK := send(t, a, map[string]any{"clientMessageId": "single-once", "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "phase6-once"})
	firstMessage := receiveEvent(t, b)
	if firstMessage.Payload.MessageID != firstACK.MessageID || firstMessage.Payload.SenderID != requiredInt64(t, "RELAYIM_TEST_USER_A") {
		t.Fatalf("delivery does not match accepted ACK: ack=%#v event=%#v", firstACK, firstMessage)
	}
	retryACK := send(t, a, map[string]any{"clientMessageId": "single-once", "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "phase6-once"})
	if !retryACK.Success || retryACK.MessageID != firstACK.MessageID || retryACK.Code != "DUPLICATE" {
		t.Fatalf("retry was not idempotent: first=%#v retry=%#v", firstACK, retryACK)
	}
	conflict := sendRaw(t, a, map[string]any{"clientMessageId": "single-once", "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "different-content"})
	if conflict.Success || conflict.Code != "CLIENT_MESSAGE_ID_CONFLICT" {
		t.Fatalf("clientMessageId conflict was accepted: %#v", conflict)
	}
	waitStored(t, []int64{firstACK.MessageID})
	deleteAcceptedCache(t, requiredInt64(t, "RELAYIM_TEST_USER_A"), "single-once")
	conflict = sendRaw(t, a, map[string]any{"clientMessageId": "single-once", "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "different-content"})
	if conflict.Success || conflict.Code != "CLIENT_MESSAGE_ID_CONFLICT" {
		t.Fatalf("clientMessageId conflict after cache loss was accepted: %#v", conflict)
	}
	durableRetry := send(t, a, map[string]any{"clientMessageId": "single-once", "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "phase6-once"})
	if durableRetry.MessageID != firstACK.MessageID || durableRetry.Code != "DUPLICATE" {
		t.Fatalf("durable retry changed the canonical identity: %#v", durableRetry)
	}

	ordered := []int64{}
	for index := 0; index < 3; index++ {
		ack := send(t, a, map[string]any{"clientMessageId": fmt.Sprintf("ordered-%d", index), "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": fmt.Sprintf("ordered-%d", index)})
		ordered = append(ordered, ack.MessageID)
	}
	for index, expected := range ordered {
		got := receiveEvent(t, b)
		if got.Payload.MessageID != expected || got.Payload.Content != fmt.Sprintf("ordered-%d", index) {
			t.Fatalf("session ordering mismatch at %d: %#v", index, got.Payload)
		}
	}

	groupACK := send(t, a, map[string]any{"clientMessageId": "group-cross-node", "sessionId": groupID, "sessionType": 1, "type": 1, "content": "phase6-group"})
	for name, connection := range map[string]*websocket.Conn{"node-b": b, "node-a-second-user": c} {
		delivered := receiveEvent(t, connection)
		if delivered.Payload.MessageID != groupACK.MessageID {
			t.Fatalf("%s received %#v", name, delivered.Payload)
		}
	}
	_ = b.Close()
	waitOfflineRoute(t, userB)
	offlineACK := send(t, a, map[string]any{"clientMessageId": "single-offline", "receiverId": userB, "sessionId": singleID, "sessionType": 0, "type": 1, "content": "phase6-offline"})

	waitStored(t, append(append([]int64{firstACK.MessageID, groupACK.MessageID, offlineACK.MessageID}, ordered...), retryACK.MessageID))
	if count := countKafkaClientID(t, requiredInt64(t, "RELAYIM_TEST_USER_A"), "single-once"); count != 1 {
		t.Fatalf("canonical clientMessageId was published %d times, want one", count)
	}
}

func waitOfflineRoute(t *testing.T, userID int64) {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("RELAYIM_REDIS_ADDR"), Password: os.Getenv("RELAYIM_REDIS_PASSWORD")})
	defer client.Close()
	key := os.Getenv("RELAYIM_REDIS_NAMESPACE") + ":ws:user:" + strconv.FormatInt(userID, 10)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if client.Exists(context.Background(), key).Val() == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("closed user route remains online")
}

type ack struct {
	Success         bool   `json:"success"`
	Code            string `json:"code"`
	MessageID       int64  `json:"messageId"`
	ClientMessageID string `json:"clientMessageId"`
}

func send(t *testing.T, connection *websocket.Conn, message map[string]any) ack {
	t.Helper()
	response := sendRaw(t, connection, message)
	if !response.Success || response.MessageID <= 0 {
		t.Fatalf("message was not accepted: %#v", response)
	}
	return response
}

func sendRaw(t *testing.T, connection *websocket.Conn, message map[string]any) ack {
	t.Helper()
	if err := connection.WriteJSON(message); err != nil {
		t.Fatal(err)
	}
	_ = connection.SetReadDeadline(time.Now().Add(10 * time.Second))
	var response ack
	if err := connection.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	return response
}

func deleteAcceptedCache(t *testing.T, senderID int64, clientID string) {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("RELAYIM_REDIS_ADDR"), Password: os.Getenv("RELAYIM_REDIS_PASSWORD")})
	defer client.Close()
	digest := sha256.Sum256([]byte(clientID))
	key := os.Getenv("RELAYIM_REDIS_NAMESPACE") + ":message:dedupe:" + strconv.FormatInt(senderID, 10) + ":" + hex.EncodeToString(digest[:16]) + ":accepted:v2"
	if err := client.Del(context.Background(), key).Err(); err != nil {
		t.Fatal(err)
	}
}

func receiveEvent(t *testing.T, connection *websocket.Conn) event.MessageEvent {
	t.Helper()
	_ = connection.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, payload, err := connection.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	messageEvent, err := event.DecodeMessage(payload)
	if err != nil {
		t.Fatalf("delivery is not canonical event: %v payload=%s", err, payload)
	}
	return messageEvent
}

func dial(t *testing.T, uri, token string) *websocket.Conn {
	t.Helper()
	headers := http.Header{"Origin": []string{os.Getenv("RELAYIM_TEST_WS_ORIGIN")}, "Authorization": []string{"Bearer " + token}}
	connection, response, err := websocket.DefaultDialer.Dial(uri, headers)
	if err != nil {
		t.Fatalf("dial %s response=%v: %v", uri, response, err)
	}
	return connection
}

func waitStored(t *testing.T, messageIDs []int64) {
	t.Helper()
	db, err := sql.Open("mysql", os.Getenv("RELAYIM_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	unique := map[int64]struct{}{}
	for _, id := range messageIDs {
		unique[id] = struct{}{}
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		if err = db.QueryRow("SELECT COUNT(*) FROM message WHERE message_id IN ("+placeholders(len(unique))+")", int64Args(unique)...).Scan(&count); err == nil && count == len(unique) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("messages were not stored: %v", unique)
}

// The deduplication key is scoped to a sender. Other test fixtures sharing
// the same broker can legitimately use the same clientMessageId.
func countKafkaClientID(t *testing.T, senderID int64, clientID string) int {
	t.Helper()
	count := 0
	for partition := 0; partition < 3; partition++ {
		reader := kafkago.NewReader(kafkago.ReaderConfig{Brokers: []string{os.Getenv("RELAYIM_TEST_KAFKA_BROKER")}, Topic: event.MessageTopic, Partition: partition, StartOffset: kafkago.FirstOffset, MinBytes: 1, MaxBytes: 1 << 20, MaxWait: 100 * time.Millisecond})
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		for {
			message, err := reader.ReadMessage(ctx)
			if err != nil {
				break
			}
			var envelope struct {
				Payload struct {
					SenderID        int64  `json:"senderId"`
					ClientMessageID string `json:"clientMessageId"`
				} `json:"payload"`
			}
			if json.Unmarshal(message.Value, &envelope) == nil && envelope.Payload.SenderID == senderID && envelope.Payload.ClientMessageID == clientID {
				count++
			}
		}
		cancel()
		_ = reader.Close()
	}
	return count
}

func placeholders(count int) string {
	result := "?"
	for index := 1; index < count; index++ {
		result += ",?"
	}
	return result
}
func int64Args(values map[int64]struct{}) []any {
	args := make([]any, 0, len(values))
	for value := range values {
		args = append(args, value)
	}
	return args
}
func requiredInt64(t *testing.T, name string) int64 {
	t.Helper()
	value, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil || value <= 0 {
		t.Fatalf("%s is invalid", name)
	}
	return value
}
