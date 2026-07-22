package redpacket

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	redis "github.com/redis/go-redis/v9"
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

func TestClaimRecordsReceiveRetentionWithoutRetryExtension(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	keys, _ := NewKeyBuilder("relayim-test")
	state, _ := NewRedisState(client, keys, 48*time.Hour, 24*time.Hour)
	now := time.Now().UTC()
	state.now = func() time.Time { return now }
	if err := state.Initialize(context.Background(), 7, now.Add(time.Hour), []int64{2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Claim(context.Background(), 7, 8, "claim-1"); err != nil {
		t.Fatal(err)
	}
	first := client.TTL(context.Background(), state.keys.Records(7)).Val()
	if first <= 0 || first > state.claimRetention {
		t.Fatalf("first claim records TTL=%s", first)
	}
	server.FastForward(time.Hour)
	if _, err := state.Claim(context.Background(), 7, 8, "duplicate"); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Claim(context.Background(), 7, 9, "claim-2"); err != nil {
		t.Fatal(err)
	}
	remaining := client.TTL(context.Background(), state.keys.Records(7)).Val()
	if remaining <= 0 || remaining >= first {
		t.Fatalf("claim retry/new claim extended records TTL: first=%s remaining=%s", first, remaining)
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

func TestExpirationWaitsForUnsettledReplayThenDoesNotRefundCompletedPacket(t *testing.T) {
	state, client := newTestState(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	state.now = func() time.Time { return now }
	if err := state.Initialize(ctx, 7, now.Add(time.Hour), []int64{5}); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Claim(ctx, 7, 8, "claim-pending-replay"); err != nil {
		t.Fatal(err)
	}
	if err := client.ZAdd(ctx, state.keys.Expire(), redis.Z{Score: float64(now.Add(-time.Second).UnixMilli()), Member: "7"}).Err(); err != nil {
		t.Fatal(err)
	}
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	lock, _ := NewRedisLock(client, state.keys.Lock(), "node-a", 2*time.Millisecond)
	runner, _ := NewExpirationRunner(store, state, lock, ExpirationConfig{Interval: time.Millisecond, LockTTL: 2 * time.Millisecond, ProcessingTimeout: 3 * time.Millisecond, BatchSize: 10})
	packetColumns := []string{"red_packet_id", "sender_id", "session_id", "message_id", "session_type", "red_packet_wrapper_text", "red_packet_type", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time", "created_time"}
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\?").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(packetColumns).AddRow(7, 1, 9, 10, 0, "", TypeNormal, 5, 1, 0, 0, 0, StatusActive, 0, now.Add(-time.Second), now.Add(-time.Hour)))
	if err := runner.runOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if client.Exists(ctx, state.keys.Meta(7)).Val() != 1 {
		t.Fatal("expiration cleaned state while a durable claim still required replay")
	}
	state.now = func() time.Time { return now.Add(time.Hour) }
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\?").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(packetColumns).AddRow(7, 1, 9, 10, 0, "", TypeNormal, 5, 1, 5, 1, 0, StatusCompleted, 1, now.Add(-time.Second), now.Add(-time.Hour)))
	expireColumns := []string{"red_packet_id", "sender_id", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time"}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(expireColumns).AddRow(7, 1, 5, 1, 5, 1, 0, StatusCompleted, 1, now.Add(-time.Second)))
	mock.ExpectCommit()
	if err := runner.runOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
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
