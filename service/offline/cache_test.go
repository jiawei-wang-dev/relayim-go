package offline

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	redis "github.com/redis/go-redis/v9"
)

func TestRedisHotCacheSameMillisecondIsStableAndIdempotent(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	cache, _ := NewRedisHotCache(client, "relayim-test", 8*24*time.Hour)
	now := time.Now().UTC().Truncate(time.Millisecond)
	cache.now = func() time.Time { return now }
	for _, id := range []int64{41, 42, 43, 42} {
		if err := cache.Put(context.Background(), generated.Message{MessageId: id, SenderId: 1, SessionId: 9, Type: 1, Content: "safe", SessionType: 0, CreatedTime: now}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := cache.Before(context.Background(), 9, now.Add(time.Millisecond), 99, 10)
	if err != nil || len(rows) != 3 || rows[0].MessageId != 43 || rows[2].MessageId != 41 {
		t.Fatalf("rows=%v err=%v", ids(rows), err)
	}
}
func TestRedisHotCachePrunesSevenDayBoundary(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	cache, _ := NewRedisHotCache(client, "relayim-test", 8*24*time.Hour)
	now := time.Now().UTC().Truncate(time.Millisecond)
	cache.now = func() time.Time { return now.Add(-8 * 24 * time.Hour) }
	_ = cache.Put(context.Background(), generated.Message{MessageId: 1, SenderId: 1, SessionId: 9, Type: 1, Content: "old", CreatedTime: now.Add(-8 * 24 * time.Hour)})
	cache.now = func() time.Time { return now }
	_ = cache.Put(context.Background(), generated.Message{MessageId: 2, SenderId: 1, SessionId: 9, Type: 1, Content: "new", CreatedTime: now})
	rows, err := cache.Before(context.Background(), 9, now.Add(time.Second), 99, 10)
	if err != nil || len(rows) != 1 || rows[0].MessageId != 2 {
		t.Fatalf("rows=%v err=%v", ids(rows), err)
	}
}
