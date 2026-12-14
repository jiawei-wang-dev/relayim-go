package realtime

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	redis "github.com/redis/go-redis/v9"
)

func pendingTestDelivery(t *testing.T, values map[string]any) (*DeliveryConsumer, redis.XMessage) {
	t.Helper()
	ctx := t.Context()
	client := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { client.Close() })
	consumer, err := NewDeliveryConsumer(client, NewChannelManager(), DeliveryConsumerConfig{
		Namespace: t.Name(), NodeID: "node", ConsumerName: "first",
		ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 1, MaxDeliveries: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := consumer.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.XAdd(ctx, &redis.XAddArgs{Stream: consumer.stream, Values: values}).Err(); err != nil {
		t.Fatal(err)
	}
	streams, err := client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: DeliveryConsumerGroup, Consumer: consumer.config.ConsumerName,
		Streams: []string{consumer.stream, ">"}, Count: 1, Block: -1,
	}).Result()
	if err != nil || len(streams) != 1 || len(streams[0].Messages) != 1 {
		t.Fatalf("read delivery: streams=%v err=%v", streams, err)
	}
	return consumer, streams[0].Messages[0]
}

func checkDeliveryState(t *testing.T, c *DeliveryConsumer, wantPending, wantDead int64) {
	t.Helper()
	ctx := t.Context()
	pending, err := c.client.XPending(ctx, c.stream, DeliveryConsumerGroup).Result()
	if err != nil {
		t.Fatal(err)
	}
	live, err := c.client.XLen(ctx, c.stream).Result()
	if err != nil {
		t.Fatal(err)
	}
	dead, err := c.client.XLen(ctx, c.dlq).Result()
	if err != nil {
		t.Fatal(err)
	}
	if pending.Count != wantPending || live != wantPending || dead != wantDead {
		t.Fatalf("pending/stream/DLQ = %d/%d/%d, want %d/%d/%d", pending.Count, live, dead, wantPending, wantPending, wantDead)
	}
}

func TestDeadLetterReplay(t *testing.T) {
	c, msg := pendingTestDelivery(t, map[string]any{"event": "bad payload"})
	for range 2 {
		if err := c.process(t.Context(), msg); err != nil {
			t.Fatal(err)
		}
	}
	checkDeliveryState(t, c, 0, 1)
	entries, err := c.client.XRange(t.Context(), c.dlq, "-", "+").Result()
	if err != nil || len(entries) != 1 {
		t.Fatalf("read DLQ: entries=%v err=%v", entries, err)
	}
	fields := entries[0].Values
	if len(fields) != 5 || fields["streamEntryId"] != msg.ID || fields["messageId"] != "0" ||
		fields["reason"] != "INVALID_STREAM_ENTRY" || fields["payloadDigest"] != fmt.Sprintf("%x", sha256.Sum256([]byte("bad payload"))) {
		t.Fatalf("unexpected DLQ envelope: %v", fields)
	}
	if _, err := time.Parse(time.RFC3339Nano, fmt.Sprint(fields["failedAt"])); err != nil {
		t.Fatal(err)
	}
}

func TestDeadLetterAfterClaim(t *testing.T) {
	ctx := t.Context()
	first, msg := pendingTestDelivery(t, map[string]any{"event": "bad payload"})
	config := first.config
	config.ConsumerName = "replacement"
	next, err := NewDeliveryConsumer(first.client, NewChannelManager(), config)
	if err != nil {
		t.Fatal(err)
	}
	claimed, _, err := next.client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream: next.stream, Group: DeliveryConsumerGroup, Consumer: config.ConsumerName, Start: "0-0", Count: 1,
	}).Result()
	if err != nil || len(claimed) != 1 || claimed[0].ID != msg.ID {
		t.Fatalf("reclaim: messages=%v err=%v", claimed, err)
	}
	// The original handler resumes after ownership has moved.
	if err := first.process(ctx, msg); err != nil {
		t.Fatal(err)
	}
	checkDeliveryState(t, first, 1, 0)
	if err := next.process(ctx, claimed[0]); err != nil {
		t.Fatal(err)
	}
	checkDeliveryState(t, next, 0, 1)
}

func TestDeadLetterWriteFailureKeepsPending(t *testing.T) {
	ctx := t.Context()
	c, msg := pendingTestDelivery(t, map[string]any{"event": "bad payload"})
	if err := c.client.Set(ctx, c.dlq, "wrong type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.process(ctx, msg); err == nil {
		t.Fatal("expected DLQ write failure")
	}
	if err := c.client.Del(ctx, c.dlq).Err(); err != nil {
		t.Fatal(err)
	}
	checkDeliveryState(t, c, 1, 0)
	if err := c.process(ctx, msg); err != nil {
		t.Fatal(err)
	}
	checkDeliveryState(t, c, 0, 1)
}

func TestDeadLetterRetryExhausted(t *testing.T) {
	ctx := t.Context()
	payload, err := event.EncodeDeliveryAckNotification(10, 20, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	c, msg := pendingTestDelivery(t, map[string]any{
		"userId": 7, "connectionId": "busy", "messageId": 10, "event": string(payload),
	})
	c.config.MaxDeliveries = 1
	conn := testConnection(t, 7, "busy", newFakeSocket(), &fakeRoutes{}, 1)
	defer conn.Close()
	c.manager.Register(conn)
	if err := conn.Enqueue([]byte("queue full")); err != nil {
		t.Fatal(err)
	}
	if err := c.process(ctx, msg); err != nil {
		t.Fatal(err)
	}
	checkDeliveryState(t, c, 0, 1)
	entries, err := c.client.XRange(ctx, c.dlq, "-", "+").Result()
	if err != nil || len(entries) != 1 || entries[0].Values["messageId"] != "10" || entries[0].Values["reason"] != "DELIVERY_RETRY_EXHAUSTED" {
		t.Fatalf("exhausted delivery: entries=%v err=%v", entries, err)
	}
}
