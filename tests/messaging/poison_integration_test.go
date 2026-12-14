package messaging_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	kafkago "github.com/segmentio/kafka-go"
)

func TestPhase6PoisonDataDoesNotBlockFollowingStoreMessage(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_PHASE6") == "" {
		t.Skip("phase-6 integration environment is not set")
	}
	now := time.Now().UTC()
	// A fixed ID would let a prior run satisfy the following Store assertion.
	payload := event.MessagePayload{MessageID: now.UnixNano(), ClientMessageID: "poison-boundary", SessionID: requiredInt64(t, "RELAYIM_TEST_SINGLE_SESSION"), SenderID: requiredInt64(t, "RELAYIM_TEST_USER_A"), ReceiverID: requiredInt64(t, "RELAYIM_TEST_USER_B"), MessageType: 200, Content: "invalid legacy event", CreatedTime: now}
	poison := event.NewMessage("poison-boundary", "", "", now, payload)
	bad, err := json.Marshal(poison)
	if err != nil {
		t.Fatal(err)
	} // Deliberately bypass the now-strict producer encoder.
	payload.MessageID++
	payload.ClientMessageID = "after-poison-boundary"
	payload.MessageType = 1
	payload.Content = "must still be stored"
	good, err := event.EncodeMessage(event.NewMessage("after-poison-boundary", "", "", now, payload))
	if err != nil {
		t.Fatal(err)
	}
	writer := &kafkago.Writer{Addr: kafkago.TCP(os.Getenv("RELAYIM_TEST_KAFKA_BROKER")), Topic: event.MessageTopic, Balancer: &kafkago.Hash{}, RequiredAcks: kafkago.RequireAll}
	defer writer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	key := []byte(poison.KafkaKey())
	if err := writer.WriteMessages(ctx, kafkago.Message{Key: key, Value: bad}, kafkago.Message{Key: key, Value: good}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("mysql", os.Getenv("RELAYIM_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	digest := sha256.Sum256(bad)
	for ctx.Err() == nil {
		var stored, quarantined int
		err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM message WHERE message_id=? AND session_id=? AND sender_id=?`, payload.MessageID, payload.SessionID, payload.SenderID).Scan(&stored)
		if err != nil {
			t.Fatal(err)
		}
		err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM dead_letter_event WHERE source='message-store' AND payload_digest=?`, hex.EncodeToString(digest[:])).Scan(&quarantined)
		if err != nil {
			t.Fatal(err)
		}
		if stored == 1 && quarantined >= 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("poison record was not quarantined before processing the following message")
}
