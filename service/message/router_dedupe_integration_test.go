package message

import (
	"context"
	"os"
	"testing"
	"time"

	redis "github.com/redis/go-redis/v9"
)

// Opt-in real Redis verification. Only touches a fresh namespace and its keys.
func TestRedisDeliveryEnqueueRealRedis(t *testing.T) {
	address := os.Getenv("RELAYIM_DEDUPE_TEST_REDIS_ADDR")
	if address == "" {
		t.Skip("real Redis opt-in")
	}
	client := redis.NewClient(&redis.Options{Addr: address, Password: os.Getenv("RELAYIM_DEDUPE_TEST_REDIS_PASSWORD")})
	stream := newDedupeTestStream(t, client, "dedupe-integration-"+time.Now().Format("20060102150405.000000000"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	delivery := Delivery{MessageID: 101, UserID: 302, NodeID: "b", ConnectionID: "connection", EventJSON: "chat-event"}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Del(cleanup, stream.Key("b"), stream.dedupeKey(delivery)).Err(); err != nil {
			t.Error("clean isolated test keys:", err)
		}
	}()
	for i := 0; i < 2; i++ {
		if err := stream.Add(ctx, delivery); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := client.XLen(ctx, stream.Key("b")).Result(); err != nil || got != 1 {
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("entries=%d", got)
	}
	entries, err := client.XRange(ctx, stream.Key("b"), "-", "+").Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatal(entries)
	}
	if err := client.XDel(ctx, stream.Key("b"), entries[0].ID).Err(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Add(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	if got, err := client.XLen(ctx, stream.Key("b")).Result(); err != nil || got != 0 {
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("replay recreated removed entry: %d", got)
	}
}
