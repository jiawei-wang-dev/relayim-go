package redpacket

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type fakeRPOutbox struct {
	rows               []generated.OutboxEvent
	published, retried []int64
	publishErr         error
}

func (f *fakeRPOutbox) ClaimOutbox(context.Context, string, time.Time, time.Duration, int) ([]generated.OutboxEvent, error) {
	return f.rows, nil
}
func (f *fakeRPOutbox) PublishOutbox(_ context.Context, id int64, _ string) error {
	f.published = append(f.published, id)
	return f.publishErr
}
func (f *fakeRPOutbox) RetryOutbox(_ context.Context, id int64, _ string, _ time.Time, _ int, _ string) error {
	f.retried = append(f.retried, id)
	return nil
}

type fakeRPPublisher struct {
	values [][]byte
	err    error
}

func (f *fakeRPPublisher) KPushBytes(_ context.Context, _, _ string, value []byte) error {
	f.values = append(f.values, value)
	return f.err
}
func outboxRow(t *testing.T) generated.OutboxEvent {
	t.Helper()
	now := time.Now().UTC()
	message := event.NewMessage("message-event", "trace", "request", now, event.MessagePayload{MessageID: 4, ClientMessageID: "request", SessionID: 5, SessionType: 0, SenderID: 6, ReceiverID: 7, MessageType: 3, Content: `{"redPacketId":"3"}`, CreatedTime: now})
	payload, err := json.Marshal(event.RedPacketOutboxPayload{RedPacketID: 3, ExpiresTime: now.Add(time.Hour), Amounts: []int64{2, 3}, Message: message})
	if err != nil {
		t.Fatal(err)
	}
	return generated.OutboxEvent{EventId: 2, Payload: payload, CreatedTime: now}
}
func TestOutboxInitializesRedisPublishesAndMarks(t *testing.T) {
	state, _ := newTestState(t)
	store := &fakeRPOutbox{rows: []generated.OutboxEvent{outboxRow(t)}}
	publisher := &fakeRPPublisher{}
	runner, _ := NewOutboxRunner(store, state, publisher, "owner", time.Millisecond, time.Second, 3)
	if err := runner.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(publisher.values) != 1 || len(store.published) != 1 || len(store.retried) != 0 {
		t.Fatalf("published=%v retried=%v", store.published, store.retried)
	}
}
func TestOutboxKafkaFailureRetainsRetryAndRedisReplayIsIdempotent(t *testing.T) {
	state, client := newTestState(t)
	store := &fakeRPOutbox{rows: []generated.OutboxEvent{outboxRow(t)}}
	publisher := &fakeRPPublisher{err: errors.New("kafka down")}
	runner, _ := NewOutboxRunner(store, state, publisher, "owner", time.Millisecond, time.Second, 3)
	if err := runner.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.retried) != 1 || len(store.published) != 0 {
		t.Fatalf("published=%v retried=%v", store.published, store.retried)
	}
	publisher.err = nil
	if err := runner.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if count := client.LLen(context.Background(), state.keys.Pool(3)).Val(); count != 2 {
		t.Fatalf("pool duplicated: %d", count)
	}
}
func TestOutboxStateUpdateFailureReturnsForRecovery(t *testing.T) {
	state, _ := newTestState(t)
	store := &fakeRPOutbox{rows: []generated.OutboxEvent{outboxRow(t)}, publishErr: errors.New("database down")}
	runner, _ := NewOutboxRunner(store, state, &fakeRPPublisher{}, "owner", time.Millisecond, time.Second, 3)
	if err := runner.runBatch(context.Background()); err == nil {
		t.Fatal("state update failure swallowed")
	}
}

func TestExpiredOutboxReplayPublishesWithoutResurrectingClaimableMoney(t *testing.T) {
	for _, initialized := range []bool{false, true} {
		t.Run(fmt.Sprint("initialized=", initialized), func(t *testing.T) {
			state, client := newTestState(t)
			row := outboxRow(t)
			var payload event.RedPacketOutboxPayload
			if err := json.Unmarshal(row.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if initialized {
				if err := state.Initialize(context.Background(), payload.RedPacketID, payload.ExpiresTime, payload.Amounts); err != nil {
					t.Fatal(err)
				}
				if _, err := state.Claim(context.Background(), payload.RedPacketID, 99, "accepted-before-expiry"); err != nil {
					t.Fatal(err)
				}
			}
			state.now = func() time.Time { return payload.ExpiresTime.Add(time.Hour) }
			store := &fakeRPOutbox{rows: []generated.OutboxEvent{row}}
			publisher := &fakeRPPublisher{}
			runner, _ := NewOutboxRunner(store, state, publisher, "owner", time.Millisecond, time.Second, 3)
			if err := runner.runBatch(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(store.published) != 1 || len(store.retried) != 0 || len(publisher.values) != 1 {
				t.Fatalf("expired replay was stuck: %+v", store)
			}
			claim, err := state.Claim(context.Background(), payload.RedPacketID, 100, "after-expiry")
			if err != nil || claim.Code != ClaimExpired {
				t.Fatalf("expired replay allowed claim: %+v %v", claim, err)
			}
			if !initialized && client.LLen(context.Background(), state.keys.Pool(payload.RedPacketID)).Val() != 0 {
				t.Fatal("expired replay recreated pool")
			}
			if initialized && client.HGet(context.Background(), state.keys.Records(payload.RedPacketID), "99").Val() == "" {
				t.Fatal("existing accepted claim was lost")
			}
			if _, err := client.ZScore(context.Background(), state.keys.Expire(), strconv.FormatInt(payload.RedPacketID, 10)).Result(); err != nil {
				t.Fatal("expired refund work not scheduled")
			}
			if err := state.Cleanup(context.Background(), payload.RedPacketID); err != nil {
				t.Fatal(err)
			}
			if err := runner.runBatch(context.Background()); err != nil {
				t.Fatal(err)
			}
			if client.LLen(context.Background(), state.keys.Pool(payload.RedPacketID)).Val() != 0 {
				t.Fatal("replay after cleanup resurrected pool")
			}
		})
	}
}

func TestOutboxClaimUsesOwnerLeaseAndExpiredClaimIsRecoverable(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	now := time.Now().UTC().Truncate(time.Millisecond)
	ttl := 5 * time.Second
	columns := []string{"event_id", "aggregate_type", "aggregate_id", "event_type", "event_version", "payload", "status", "retry_count", "next_retry_at", "last_error", "created_time", "updated_time", "published_time"}
	row := func() *sqlmock.Rows {
		return sqlmock.NewRows(columns).AddRow(7, "redpacket", "9", event.RedPacketCreatedType, 1, []byte(`{}`), 0, 0, now, sql.NullString{}, now, now, sql.NullTime{})
	}
	for attempt, owner := range []string{"node-a", "node-b"} {
		claimTime := now.Add(time.Duration(attempt) * (ttl + time.Second))
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT event_id.*FOR UPDATE SKIP LOCKED").WithArgs(event.RedPacketCreatedType, claimTime, claimTime, 1).WillReturnRows(row())
		mock.ExpectExec("UPDATE outbox_event SET locked_by=").WithArgs(owner, claimTime.Add(ttl), int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		rows, err := store.ClaimOutbox(context.Background(), owner, claimTime, ttl, 1)
		if err != nil || len(rows) != 1 || rows[0].EventId != 7 {
			t.Fatalf("attempt=%d rows=%v err=%v", attempt, rows, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTerminalOutboxReplayIsLockedAuditedAndConditional(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	now := time.Now().UTC().Truncate(time.Millisecond)
	store.now = func() time.Time { return now }
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status,retry_count,last_error,event_type FROM outbox_event.*FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"status", "retry_count", "last_error", "event_type"}).AddRow(2, 20, "KAFKA_FAILED", event.RedPacketCreatedType))
	mock.ExpectExec("INSERT INTO red_packet_outbox_replay_audit").WithArgs(sqlmock.AnyArg(), int64(7), "operator-a", int64(20), "KAFKA_FAILED", now).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE outbox_event SET status=0").WithArgs(now, "REPLAY_REQUESTED", now, int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.ReplayTerminalOutbox(context.Background(), 7, "operator-a"); err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status,retry_count,last_error,event_type FROM outbox_event.*FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"status", "retry_count", "last_error", "event_type"}).AddRow(0, 0, "REPLAY_REQUESTED", event.RedPacketCreatedType))
	mock.ExpectRollback()
	if err := store.ReplayTerminalOutbox(context.Background(), 7, "operator-a"); !errors.Is(err, ErrOutboxNotTerminal) {
		t.Fatalf("repeat replay error=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
