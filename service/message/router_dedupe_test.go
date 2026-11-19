package message

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	redis "github.com/redis/go-redis/v9"
)

func TestRedisDeliveryEnqueueReplayAfterAck(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	stream := newDedupeTestStream(t, client, "dedupe-test")
	ctx := context.Background()
	delivery := Delivery{MessageID: 101, UserID: 302, NodeID: "b", ConnectionID: "connection-1", EventJSON: `{"eventId":"chat-101"}`}
	if err := stream.Add(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	// Simulate a delivered entry being acknowledged and removed before Kafka
	// repeats the same record. A check of current stream entries is insufficient.
	entries := client.XRange(ctx, stream.Key("b"), "-", "+").Val()
	if len(entries) != 1 {
		t.Fatal(entries)
	}
	if err := client.XDel(ctx, stream.Key("b"), entries[0].ID).Err(); err != nil {
		t.Fatal(err)
	}
	server.FastForward(time.Hour)
	ttl := client.PTTL(ctx, stream.dedupeKey(delivery)).Val()
	var wg sync.WaitGroup
	failures := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := stream.Add(ctx, delivery); err != nil {
				failures <- err
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	if n := client.XLen(ctx, stream.Key("b")).Val(); n != 0 {
		t.Fatalf("replay re-enqueued %d entries", n)
	}
	if got := client.PTTL(ctx, stream.dedupeKey(delivery)).Val(); got != ttl {
		t.Fatal("replay extended retention", got, ttl)
	}
	// A reconnect and a distinct notification must not be suppressed.
	delivery.ConnectionID = "connection-2"
	if err := stream.Add(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	delivery.EventJSON = `{"eventId":"read-ack-101"}`
	if err := stream.Add(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	if n := client.XLen(ctx, stream.Key("b")).Val(); n != 2 {
		t.Fatalf("distinct deliveries suppressed: %d", n)
	}
}

func TestRedisDeliveryEnqueueFailureCanRetry(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	stream := newDedupeTestStream(t, client, "retry-test")
	ctx := context.Background()
	delivery := Delivery{MessageID: 101, UserID: 302, NodeID: "b", ConnectionID: "one", EventJSON: "event"}
	if err := client.Set(ctx, stream.Key("b"), "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Add(ctx, delivery); err == nil {
		t.Fatal("XADD failure swallowed")
	}
	if client.Exists(ctx, stream.dedupeKey(delivery)).Val() != 0 {
		t.Fatal("failed enqueue left dedupe receipt")
	}
	if err := client.Del(ctx, stream.Key("b")).Err(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Add(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	if n := client.XLen(ctx, stream.Key("b")).Val(); n != 1 {
		t.Fatal(n)
	}
}

func TestDeliveryEnqueueReceiptHasBoundedRetentionAndRecipientScope(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	stream := newDedupeTestStream(t, client, "bounded-dedupe")
	ctx := context.Background()
	d := Delivery{MessageID: 101, UserID: 302, NodeID: "b", ConnectionID: "same", EventJSON: "chat"}
	if err := stream.Add(ctx, d); err != nil {
		t.Fatal(err)
	}
	other := d
	other.UserID++
	if err := stream.Add(ctx, other); err != nil {
		t.Fatal(err)
	}
	if client.XLen(ctx, stream.Key("b")).Val() != 2 {
		t.Fatal("recipient delivery suppressed")
	}
	server.FastForward(deliveryEnqueueDedupeTTL + time.Second)
	if err := stream.Add(ctx, d); err != nil {
		t.Fatal(err)
	}
	if client.XLen(ctx, stream.Key("b")).Val() != 3 {
		t.Fatal("receipt did not expire")
	}
}

func newDedupeTestStream(t *testing.T, client *redis.Client, namespace string) *RedisDeliveryStream {
	t.Helper()
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	stream, err := NewRedisDeliveryStream(client, namespace)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}
