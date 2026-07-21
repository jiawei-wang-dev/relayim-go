package redpacket

import (
	"context"
	"errors"
	redis "github.com/redis/go-redis/v9"
	"testing"
	"time"
)

func TestClaimRelayPublishFailureLeavesPendingThenACKsSuccess(t *testing.T) {
	state, client := newTestState(t)
	publisher := &fakeRPPublisher{err: errors.New("kafka down")}
	relay, _ := NewClaimRelay(client, state.keys, publisher, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 3})
	if err := relay.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	id, err := client.XAdd(context.Background(), &redis.XAddArgs{Stream: state.keys.ReceiveStream(), Values: map[string]any{"claimId": "claim-1", "redPacketId": 7, "receiverId": 8, "amount": 9, "receivedAt": time.Now().UnixMilli()}}).Result()
	if err != nil {
		t.Fatal(err)
	}
	streams, err := client.XReadGroup(context.Background(), &redis.XReadGroupArgs{Group: ClaimRelayGroup, Consumer: "node-a", Streams: []string{state.keys.ReceiveStream(), ">"}, Count: 1}).Result()
	if err != nil {
		t.Fatal(err)
	}
	message := streams[0].Messages[0]
	if err = relay.process(context.Background(), message); err == nil {
		t.Fatal("publish failure swallowed")
	}
	pending, err := client.XPending(context.Background(), state.keys.ReceiveStream(), ClaimRelayGroup).Result()
	if err != nil || pending.Count != 1 {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	publisher.err = nil
	if err = relay.process(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	pending, err = client.XPending(context.Background(), state.keys.ReceiveStream(), ClaimRelayGroup).Result()
	if err != nil || pending.Count != 0 || client.XLen(context.Background(), state.keys.ReceiveStream()).Val() != 0 {
		t.Fatalf("id=%s pending=%+v err=%v", id, pending, err)
	}
}
func TestClaimRelayDeadLettersPoisonEntry(t *testing.T) {
	state, client := newTestState(t)
	relay, _ := NewClaimRelay(client, state.keys, &fakeRPPublisher{}, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 3})
	if err := relay.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := relay.process(context.Background(), redis.XMessage{ID: "1-0", Values: map[string]any{"amount": "not-an-integer"}}); err != nil {
		t.Fatal(err)
	}
	if got := client.XLen(context.Background(), state.keys.ReceiveDLQ()).Val(); got != 1 {
		t.Fatalf("DLQ entries=%d", got)
	}
}
func TestParseClaimRejectsClientControlledInvalidAmount(t *testing.T) {
	if _, err := parseClaim(map[string]any{"claimId": "x", "redPacketId": "7", "receiverId": "8", "amount": "-1", "receivedAt": "1"}); err == nil {
		t.Fatal("negative amount accepted")
	}
}
