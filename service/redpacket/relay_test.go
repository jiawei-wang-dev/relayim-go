package redpacket

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	redis "github.com/redis/go-redis/v9"
)

type fakeClaimFailureStore struct {
	failures []ClaimFailure
	err      error
}

type fakeClaimReplayStore struct {
	rows               []ClaimFailure
	completed, retried []string
}

func (f *fakeClaimReplayStore) ClaimReplayFailures(context.Context, string, time.Time, time.Duration, int) ([]ClaimFailure, error) {
	return append([]ClaimFailure(nil), f.rows...), nil
}
func (f *fakeClaimReplayStore) CompleteClaimReplay(_ context.Context, claimID, _ string) error {
	f.completed = append(f.completed, claimID)
	f.rows = nil
	return nil
}
func (f *fakeClaimReplayStore) RetryClaimReplay(_ context.Context, claimID, _ string, _ time.Time, _ string) error {
	f.retried = append(f.retried, claimID)
	return nil
}

func (f *fakeClaimFailureStore) SaveClaimFailure(_ context.Context, failure ClaimFailure) error {
	if f.err != nil {
		return f.err
	}
	f.failures = append(f.failures, failure)
	return nil
}

func TestClaimRelayPublishFailureLeavesPendingThenACKsSuccess(t *testing.T) {
	state, client := newTestState(t)
	publisher := &fakeRPPublisher{err: errors.New("kafka down")}
	relay, _ := NewClaimRelay(client, state.keys, publisher, &fakeClaimFailureStore{}, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 3})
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
	relay, _ := NewClaimRelay(client, state.keys, &fakeRPPublisher{}, &fakeClaimFailureStore{}, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 3})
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

func TestValidClaimRetryExhaustionPersistsReplayablePayloadBeforeACK(t *testing.T) {
	state, client := newTestState(t)
	failures := &fakeClaimFailureStore{}
	relay, err := NewClaimRelay(client, state.keys, &fakeRPPublisher{err: errors.New("kafka down")}, failures, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = relay.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	receivedAt := time.Now().UTC().Truncate(time.Millisecond)
	id, err := client.XAdd(context.Background(), &redis.XAddArgs{Stream: state.keys.ReceiveStream(), Values: map[string]any{"claimId": "claim-replay", "redPacketId": 7, "receiverId": 8, "amount": 9, "receivedAt": receivedAt.UnixMilli()}}).Result()
	if err != nil {
		t.Fatal(err)
	}
	streams, err := client.XReadGroup(context.Background(), &redis.XReadGroupArgs{Group: ClaimRelayGroup, Consumer: "node-a", Streams: []string{state.keys.ReceiveStream(), ">"}, Count: 1}).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err = relay.process(context.Background(), streams[0].Messages[0]); err != nil {
		t.Fatal(err)
	}
	if len(failures.failures) != 1 {
		t.Fatalf("durable failures=%d", len(failures.failures))
	}
	failure := failures.failures[0]
	if failure.ClaimID != "claim-replay" || failure.RedPacketID != 7 || failure.ReceiverID != 8 || failure.Amount != 9 || failure.EventVersion != 1 || failure.OriginalStreamID != id || failure.RetryReason != "KAFKA_RETRY_EXHAUSTED" || failure.RetryCount < 1 || !failure.ReceivedAt.Equal(receivedAt) {
		t.Fatalf("incomplete replay payload: %+v", failure)
	}
	if pending := client.XPending(context.Background(), state.keys.ReceiveStream(), ClaimRelayGroup).Val(); pending.Count != 0 {
		t.Fatalf("source remained pending after durable save: %+v", pending)
	}
}

func TestValidClaimDurableSaveFailureKeepsOriginalPending(t *testing.T) {
	state, client := newTestState(t)
	relay, _ := NewClaimRelay(client, state.keys, &fakeRPPublisher{err: errors.New("kafka down")}, &fakeClaimFailureStore{err: errors.New("mysql down")}, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 1})
	_ = relay.Initialize(context.Background())
	_, _ = client.XAdd(context.Background(), &redis.XAddArgs{Stream: state.keys.ReceiveStream(), Values: map[string]any{"claimId": "claim-pending", "redPacketId": 7, "receiverId": 8, "amount": 9, "receivedAt": time.Now().UnixMilli()}}).Result()
	streams, _ := client.XReadGroup(context.Background(), &redis.XReadGroupArgs{Group: ClaimRelayGroup, Consumer: "node-a", Streams: []string{state.keys.ReceiveStream(), ">"}, Count: 1}).Result()
	if err := relay.process(context.Background(), streams[0].Messages[0]); err == nil {
		t.Fatal("durable save failure was swallowed")
	}
	if pending := client.XPending(context.Background(), state.keys.ReceiveStream(), ClaimRelayGroup).Val(); pending.Count != 1 {
		t.Fatalf("source was ACKed without durable save: %+v", pending)
	}
}

func TestDurableClaimReplayUsesOriginalClaimIdentityAndCompletesOnce(t *testing.T) {
	receivedAt := time.Now().UTC().Truncate(time.Millisecond)
	store := &fakeClaimReplayStore{rows: []ClaimFailure{{ClaimID: "claim-original", RedPacketID: 7, ReceiverID: 8, Amount: 9, ReceivedAt: receivedAt, EventVersion: 1, OriginalStreamID: "10-0", RetryReason: "KAFKA_RETRY_EXHAUSTED", RetryCount: 5}}}
	publisher := &fakeRPPublisher{}
	replayer, err := NewClaimFailureReplayer(store, publisher, "node-a", time.Millisecond, time.Second, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err = replayer.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(publisher.values) != 1 || len(store.completed) != 1 || store.completed[0] != "claim-original" {
		t.Fatalf("published=%d completed=%v", len(publisher.values), store.completed)
	}
	decoded, err := event.DecodeRedPacketClaimed(publisher.values[0])
	if err != nil {
		t.Fatal(err)
	}
	if decoded.EventID != "claim-original" || decoded.Payload.ClaimID != "claim-original" || decoded.Payload.Amount != 9 {
		t.Fatalf("replay identity changed: %+v", decoded)
	}
	if err = replayer.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(publisher.values) != 1 {
		t.Fatalf("completed failure replayed again: %d", len(publisher.values))
	}
}

func TestExhaustedValidClaimReplaySettlesExactlyOnce(t *testing.T) {
	state, client := newTestState(t)
	failures := &fakeClaimFailureStore{}
	relay, err := NewClaimRelay(client, state.keys, &fakeRPPublisher{err: errors.New("kafka down")}, failures, ClaimRelayConfig{ConsumerName: "node-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = relay.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	received := time.Now().UTC().Truncate(time.Millisecond)
	_, err = client.XAdd(context.Background(), &redis.XAddArgs{Stream: state.keys.ReceiveStream(), Values: map[string]any{"claimId": "claim-money", "redPacketId": 7, "receiverId": 8, "amount": 9, "receivedAt": received.UnixMilli()}}).Result()
	if err != nil {
		t.Fatal(err)
	}
	streams, err := client.XReadGroup(context.Background(), &redis.XReadGroupArgs{Group: ClaimRelayGroup, Consumer: "node-a", Streams: []string{state.keys.ReceiveStream(), ">"}, Count: 1}).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err = relay.process(context.Background(), streams[0].Messages[0]); err != nil {
		t.Fatal(err)
	}
	replayStore := &fakeClaimReplayStore{rows: failures.failures}
	publisher := &fakeRPPublisher{}
	replayer, _ := NewClaimFailureReplayer(replayStore, publisher, "node-a", time.Millisecond, time.Second, 10)
	if err = replayer.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	claimed, err := event.DecodeRedPacketClaimed(publisher.values[0])
	if err != nil {
		t.Fatal(err)
	}
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	columns := []string{"red_packet_id", "sender_id", "session_id", "message_id", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time", "created_time"}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 9, 10, 20, 2, 0, 0, 0, 0, 0, received.Add(time.Hour), received))
	mock.ExpectExec("INSERT IGNORE INTO red_packet_receive").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE user_balance SET balance=balance\\+").WithArgs(int64(9), int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO balance_log").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE red_packet SET received_count").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err = store.SettleClaim(context.Background(), claimed.Payload); err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 9, 10, 20, 2, 9, 1, 0, 0, 1, received.Add(time.Hour), received))
	mock.ExpectExec("INSERT IGNORE INTO red_packet_receive").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT amount FROM red_packet_receive").WithArgs(int64(7), int64(8)).WillReturnRows(sqlmock.NewRows([]string{"amount"}).AddRow(9))
	mock.ExpectCommit()
	if err = store.SettleClaim(context.Background(), claimed.Payload); err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestParseClaimRejectsClientControlledInvalidAmount(t *testing.T) {
	if _, err := parseClaim(map[string]any{"claimId": "x", "redPacketId": "7", "receiverId": "8", "amount": "-1", "receivedAt": "1"}); err == nil {
		t.Fatal("negative amount accepted")
	}
}
