package redpacket

import (
	"context"
	"github.com/alicebob/miniredis/v2"
	redis "github.com/redis/go-redis/v9"
	"testing"
	"time"
)

func newTestState(t *testing.T) (*RedisState, *redis.Client) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	keys, _ := NewKeyBuilder("relayim-test")
	state, _ := NewRedisState(client, keys, 48*time.Hour, 24*time.Hour)
	return state, client
}
func TestRedisPoolInitializationAndClaimAreAtomicIdempotent(t *testing.T) {
	state, client := newTestState(t)
	now := time.Now().UTC()
	state.now = func() time.Time { return now }
	if err := state.Initialize(context.Background(), 7, now.Add(time.Hour), []int64{2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := state.Initialize(context.Background(), 7, now.Add(time.Hour), []int64{99}); err != nil {
		t.Fatal(err)
	}
	if count := client.LLen(context.Background(), state.keys.Pool(7)).Val(); count != 2 {
		t.Fatalf("pool=%d", count)
	}
	first, err := state.Claim(context.Background(), 7, 8, "claim-1")
	if err != nil || first.Code != ClaimSuccess || first.Amount != 2 || first.Completed {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	duplicate, err := state.Claim(context.Background(), 7, 8, "claim-2")
	if err != nil || duplicate.Code != ClaimDuplicate || duplicate.Amount != 2 {
		t.Fatalf("duplicate=%+v err=%v", duplicate, err)
	}
	second, err := state.Claim(context.Background(), 7, 9, "claim-3")
	if err != nil || second.Amount != 3 || !second.Completed {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	empty, _ := state.Claim(context.Background(), 7, 10, "claim-4")
	if empty.Code != ClaimEmpty {
		t.Fatalf("empty/depleted=%+v", empty)
	}
	if length := client.XLen(context.Background(), state.keys.ReceiveStream()).Val(); length != 2 {
		t.Fatalf("stream=%d", length)
	}
	count, total, err := state.ClaimedTotals(context.Background(), 7)
	if err != nil || count != 2 || total != 5 {
		t.Fatalf("claimed count=%d total=%d err=%v", count, total, err)
	}
}
func TestRedisClaimRejectsExpiredBeforePop(t *testing.T) {
	state, client := newTestState(t)
	now := time.Now().UTC()
	state.now = func() time.Time { return now }
	_ = state.Initialize(context.Background(), 7, now.Add(time.Second), []int64{5})
	state.now = func() time.Time { return now.Add(2 * time.Second) }
	result, err := state.Claim(context.Background(), 7, 8, "claim-1")
	if err != nil || result.Code != ClaimExpired || client.LLen(context.Background(), state.keys.Pool(7)).Val() != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestExpirationProcessingAndReaperNeverDropWork(t *testing.T) {
	state, _ := newTestState(t)
	now := time.Now().UTC()
	state.now = func() time.Time { return now }
	_ = state.Initialize(context.Background(), 7, now.Add(time.Second), []int64{5})
	state.now = func() time.Time { return now.Add(2 * time.Second) }
	ids, err := state.MoveExpired(context.Background(), 10, now.Add(3*time.Second))
	if err != nil || len(ids) != 1 || ids[0] != "7" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if count, err := state.Reap(context.Background(), 10); err != nil || count != 0 {
		t.Fatalf("early reap=%d err=%v", count, err)
	}
	state.now = func() time.Time { return now.Add(4 * time.Second) }
	if count, err := state.Reap(context.Background(), 10); err != nil || count != 1 {
		t.Fatalf("reap=%d err=%v", count, err)
	}
	ids, err = state.MoveExpired(context.Background(), 10, now.Add(8*time.Second))
	if err != nil || len(ids) != 1 {
		t.Fatalf("recovered ids=%v err=%v", ids, err)
	}
}
func TestRedisLockCannotReleaseOrRenewAnotherOwner(t *testing.T) {
	state, client := newTestState(t)
	first, _ := NewRedisLock(client, state.keys.Lock(), "owner-a", time.Second)
	other, _ := NewRedisLock(client, state.keys.Lock(), "owner-b", time.Second)
	acquired, err := first.Acquire(context.Background())
	if err != nil || !acquired {
		t.Fatal(err)
	}
	if renewed, _ := other.Renew(context.Background()); renewed {
		t.Fatal("other owner renewed lock")
	}
	if err = other.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	owned, _ := first.Owned(context.Background())
	if !owned {
		t.Fatal("other owner released lock")
	}
	if renewed, _ := first.Renew(context.Background()); !renewed {
		t.Fatal("owner could not renew")
	}
	if err = first.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
}
