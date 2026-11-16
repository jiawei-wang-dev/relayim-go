package realtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	redis "github.com/redis/go-redis/v9"
)

type identityStub struct {
	payload []byte
	stored  bool
}

func (s *identityStub) Reserve(_ context.Context, candidate []byte) ([]byte, bool, error) {
	if s.payload == nil {
		s.payload = candidate
	}
	return s.payload, s.stored, nil
}

type publishCapture struct {
	payloads [][]byte
	err      error
}

func (p *publishCapture) KPushBytes(_ context.Context, _, _ string, payload []byte) error {
	p.payloads = append(p.payloads, payload)
	return p.err
}

func TestPublisherKeepsIdentityAfterRedisLossBeforeAndAfterStore(t *testing.T) {
	ctx := context.Background()
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	identity := &identityStub{}
	kafka := &publishCapture{err: errors.New("ambiguous publish outcome")}
	publisher, err := NewKafkaMessagePublisher(client, kafka, &sequenceIDs{}, "test", "node-a", time.Second, time.Hour, 2*time.Second, identity)
	if err != nil {
		t.Fatal(err)
	}
	first := CanonicalMessage{MessageID: 11, ClientMessageID: "retry", SenderID: 1, ReceiverID: 2, SessionID: 3, MessageType: 1, Content: "hello", CreatedTime: time.Now()}
	if _, _, err = publisher.Publish(ctx, first); err == nil {
		t.Fatal("ambiguous publish unexpectedly succeeded")
	}
	retry := first
	retry.MessageID++
	cache.FlushAll()
	kafka.err = nil
	got, _, err := publisher.Publish(ctx, retry)
	if err != nil || got.MessageID != first.MessageID || len(kafka.payloads) != 2 || string(kafka.payloads[0]) != string(kafka.payloads[1]) {
		t.Fatalf("retry got=%+v publishes=%d err=%v", got, len(kafka.payloads), err)
	}
	cache.FlushAll()
	identity.stored = true
	got, duplicate, err := publisher.Publish(ctx, retry)
	if err != nil || !duplicate || got.MessageID != first.MessageID || len(kafka.payloads) != 2 {
		t.Fatalf("stored retry got=%+v duplicate=%v publishes=%d err=%v", got, duplicate, len(kafka.payloads), err)
	}
	canonical, err := event.DecodeMessage(identity.payload)
	if err != nil || canonical.Payload.MessageID != first.MessageID {
		t.Fatalf("reservation got=%+v err=%v", canonical, err)
	}
}

func TestPublisherDoesNotTrustLegacyUnconfirmedAcceptanceCache(t *testing.T) {
	ctx := context.Background()
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	defer client.Close()
	message := CanonicalMessage{MessageID: 11, ClientMessageID: "legacy-cache", SenderID: 1, ReceiverID: 2, SessionID: 3, MessageType: 1, Content: "hello", CreatedTime: time.Now().UTC()}
	payload, err := event.EncodeMessage(event.NewMessage("legacy-event", "", "", time.Now().UTC(), message))
	if err != nil {
		t.Fatal(err)
	}
	pusher := &publishCapture{err: errors.New("broker unavailable")}
	publisher, _ := NewKafkaMessagePublisher(client, pusher, &sequenceIDs{}, "test", "n", time.Second, time.Hour, 2*time.Second, &identityStub{payload: payload})
	if err = client.Set(ctx, publisher.baseKey(1, message.ClientMessageID)+":accepted", payload, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = publisher.Publish(ctx, message); err == nil || len(pusher.payloads) != 1 {
		t.Fatal("legacy acks=0 cache bypassed broker confirmation")
	}
}

func TestPublisherPreservesLegacyReservationBytesAndProjectsSQLTime(t *testing.T) {
	ctx := context.Background()
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	defer client.Close()
	created := time.Date(2026, 11, 16, 0, 0, 0, 123800000, time.UTC)
	message := CanonicalMessage{MessageID: 11, ClientMessageID: "old-reservation", SenderID: 1, ReceiverID: 2, SessionID: 3, MessageType: 1, Content: "hello", CreatedTime: created}
	payload, _ := event.EncodeMessage(event.NewMessage("legacy-event", "", "", created, message))
	pusher := &publishCapture{}
	publisher, _ := NewKafkaMessagePublisher(client, pusher, &sequenceIDs{}, "test", "n", time.Second, time.Hour, 2*time.Second, &identityStub{payload: payload})
	for attempt := 0; attempt < 2; attempt++ {
		got, duplicate, err := publisher.Publish(ctx, message)
		if err != nil || duplicate != (attempt > 0) || !got.CreatedTime.Equal(event.MessageTime(created)) {
			t.Fatalf("attempt=%d got=%+v duplicate=%v err=%v", attempt, got, duplicate, err)
		}
	}
	if len(pusher.payloads) != 1 || string(pusher.payloads[0]) != string(payload) {
		t.Fatal("legacy reserved event was rewritten or republished from accepted cache")
	}
}
