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
