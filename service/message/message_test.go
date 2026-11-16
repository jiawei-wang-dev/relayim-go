package message

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	mysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	kafkago "github.com/segmentio/kafka-go"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func testPayload() event.MessagePayload {
	return event.MessagePayload{MessageID: 101, ClientMessageID: "client-1", SessionID: 201, SessionType: 0, SenderID: 301, ReceiverID: 302, MessageType: 1, Content: "hello", CreatedTime: time.Date(2026, 7, 22, 1, 2, 3, 456000000, time.UTC)}
}

func TestStoredLegacySubMillisecondReplayUsesKnownSQLProjections(t *testing.T) {
	message := testPayload()
	message.CreatedTime = message.CreatedTime.Add(800 * time.Microsecond)
	stored := StoredMessage{MessageID: message.MessageID, SenderID: message.SenderID,
		ReceiverID: sql.NullInt64{Int64: message.ReceiverID, Valid: true}, SessionID: message.SessionID,
		ClientMessageID: sql.NullString{String: message.ClientMessageID, Valid: true}, MessageType: message.MessageType,
		Content: message.Content, SessionType: message.SessionType}
	for _, projection := range []time.Time{event.MessageTime(message.CreatedTime), message.CreatedTime.Truncate(time.Millisecond)} {
		stored.CreatedTime = projection
		if !sameStoredMessage(stored, message) {
			t.Fatalf("legacy replay rejected: %v", projection)
		}
	}
	stored.CreatedTime = event.MessageTime(message.CreatedTime).Add(time.Millisecond)
	if sameStoredMessage(stored, message) {
		t.Fatal("conflicting timestamp accepted")
	}
	stored.CreatedTime = event.MessageTime(message.CreatedTime)
	stored.Content = "different intent"
	if sameStoredMessage(stored, message) {
		t.Fatal("conflicting content accepted")
	}
}

func TestSQLMessageStoreInsertsAndTreatsSameIdentityAsIdempotent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, _ := NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	payload := testPayload()
	expectSessionWriteLock(mock, payload.SessionID)
	mock.ExpectExec("INSERT INTO message").WithArgs(payload.MessageID, payload.SenderID, sql.NullInt64{Int64: payload.ReceiverID, Valid: true}, payload.SessionID, sql.NullString{String: payload.ClientMessageID, Valid: true}, payload.MessageType, payload.Content, sql.NullInt64{}, payload.SessionType, payload.CreatedTime).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	inserted, err := store.InsertIdempotent(context.Background(), payload)
	if err != nil || !inserted {
		t.Fatalf("inserted=%v err=%v", inserted, err)
	}
	expectSessionWriteLock(mock, payload.SessionID)
	mock.ExpectExec("INSERT INTO message").WillReturnError(&mysql.MySQLError{Number: 1062, Message: "duplicate"})
	mock.ExpectRollback()
	mock.ExpectQuery("SELECT message_id").WithArgs(payload.MessageID, payload.SenderID, payload.ClientMessageID, payload.MessageID).WillReturnRows(sqlmock.NewRows([]string{"message_id", "sender_id", "receiver_id", "session_id", "client_message_id", "type", "content", "reply_id", "session_type", "created_time"}).AddRow(payload.MessageID, payload.SenderID, payload.ReceiverID, payload.SessionID, payload.ClientMessageID, payload.MessageType, payload.Content, nil, payload.SessionType, payload.CreatedTime))
	inserted, err = store.InsertIdempotent(context.Background(), payload)
	if err != nil || inserted {
		t.Fatalf("duplicate inserted=%v err=%v", inserted, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLMessageStoreRetriesTransientErrorAndRejectsClientIdentityConflict(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	store, _ := NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	payload := testPayload()
	temporary := &mysql.MySQLError{Number: 1213, Message: "deadlock"}
	expectSessionWriteLock(mock, payload.SessionID)
	mock.ExpectExec("INSERT INTO message").WillReturnError(temporary)
	mock.ExpectRollback()
	if _, err := store.InsertIdempotent(context.Background(), payload); !errors.Is(err, temporary) {
		t.Fatalf("temporary error was not returned: %v", err)
	}
	expectSessionWriteLock(mock, payload.SessionID)
	mock.ExpectExec("INSERT INTO message").WillReturnError(&mysql.MySQLError{Number: 1062, Message: "duplicate client"})
	mock.ExpectRollback()
	mock.ExpectQuery("SELECT message_id").WillReturnRows(sqlmock.NewRows([]string{"message_id", "sender_id", "receiver_id", "session_id", "client_message_id", "type", "content", "reply_id", "session_type", "created_time"}).AddRow(int64(999), payload.SenderID, payload.ReceiverID, payload.SessionID, payload.ClientMessageID, payload.MessageType, payload.Content, nil, payload.SessionType, payload.CreatedTime))
	if _, err := store.InsertIdempotent(context.Background(), payload); !errors.Is(err, ErrMessageIdentityConflict) {
		t.Fatalf("identity conflict error: %v", err)
	}
}

func expectSessionWriteLock(mock sqlmock.Sqlmock, sessionID int64) {
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO message_session_write_lock").WithArgs(sessionID).WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestStorePermanentDataFailureUsesDLQButTransientErrorsStillRetry(t *testing.T) {
	payload, _ := event.EncodeMessage(event.NewMessage("poison", "", "", time.Now(), testPayload()))
	for _, number := range []uint16{1264, 1406, 1292, 1366, 3819, 1213, 1146} {
		failure := &mysql.MySQLError{Number: number}
		store := &fakeMessageStore{err: failure}
		dlq := &fakeDLQ{}
		handler, _ := NewStoreHandler(store, dlq)
		err := handler.Handle(context.Background(), payload)
		permanent := number != 1213 && number != 1146
		if permanent && (err != nil || len(dlq.entries) != 1 || dlq.entries[0].ErrorCode != "INVALID_MESSAGE_DATA") {
			t.Fatalf("number=%d dlq=%+v err=%v", number, dlq.entries, err)
		}
		if !permanent && (!errors.Is(err, failure) || len(dlq.entries) != 0) {
			t.Fatalf("dependency error lost: %v", err)
		}
	}
	store := &fakeMessageStore{}
	dlq := &fakeDLQ{}
	handler, _ := NewStoreHandler(store, dlq)
	bad := bytes.Replace(payload, []byte(`"messageType":1`), []byte(`"messageType":200`), 1)
	if err := handler.Handle(context.Background(), bad); err != nil || store.inserted != 0 || len(dlq.entries) != 1 {
		t.Fatalf("legacy poison not quarantined: %v", err)
	}
	dlq.err = errors.New("DLQ down")
	if handler.Handle(context.Background(), bad) == nil {
		t.Fatal("confirmed before durable DLQ")
	}
}

type fakeMessageStore struct {
	inserted int
	err      error
}

func (s *fakeMessageStore) InsertIdempotent(context.Context, event.MessagePayload) (bool, error) {
	s.inserted++
	return s.inserted == 1, s.err
}

type fakeDLQ struct {
	entries []DeadLetter
	err     error
}

func (d *fakeDLQ) Record(_ context.Context, entry DeadLetter) error {
	d.entries = append(d.entries, entry)
	return d.err
}

func TestStoreHandlerPoisonMessageUsesRedactedDLQAndDuplicateRestartIsSafe(t *testing.T) {
	store := &fakeMessageStore{}
	dlq := &fakeDLQ{}
	handler, _ := NewStoreHandler(store, dlq)
	if err := handler.Handle(context.Background(), []byte(`{"bad":true}`)); err != nil {
		t.Fatal(err)
	}
	if len(dlq.entries) != 1 || dlq.entries[0].ErrorCode != "INVALID_EVENT" || len(dlq.entries[0].Payload) == 0 {
		t.Fatalf("unexpected DLQ: %#v", dlq.entries)
	}
	eventBytes, _ := event.EncodeMessage(event.NewMessage("event-1", "", "", time.Now().UTC(), testPayload()))
	if err := handler.Handle(context.Background(), eventBytes); err != nil {
		t.Fatal(err)
	}
	if err := handler.Handle(context.Background(), eventBytes); err != nil {
		t.Fatal(err)
	}
	if store.inserted != 2 {
		t.Fatalf("restart duplicate was not processed idempotently: %d", store.inserted)
	}
}

type fakeReader struct {
	message   kafkago.Message
	fetched   atomic.Int64
	committed atomic.Int64
	cancel    context.CancelFunc
}

func (r *fakeReader) FetchMessage(ctx context.Context) (kafkago.Message, error) {
	if r.fetched.Add(1) == 1 {
		return r.message, nil
	}
	<-ctx.Done()
	return kafkago.Message{}, ctx.Err()
}
func (r *fakeReader) CommitMessages(context.Context, ...kafkago.Message) error {
	r.committed.Add(1)
	r.cancel()
	return nil
}
func (*fakeReader) Close() error { return nil }

type retryHandler struct{ calls atomic.Int64 }

func (h *retryHandler) Handle(context.Context, []byte) error {
	if h.calls.Add(1) == 1 {
		return errors.New("temporary MySQL failure")
	}
	return nil
}

func TestConsumerRetriesBeforeCommitAndStopsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := &fakeReader{message: kafkago.Message{Value: []byte("message")}, cancel: cancel}
	handler := &retryHandler{}
	consumer, _ := NewConsumer(reader, handler, time.Millisecond, 2*time.Millisecond)
	if err := consumer.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if handler.calls.Load() != 2 || reader.committed.Load() != 1 {
		t.Fatalf("calls=%d commits=%d", handler.calls.Load(), reader.committed.Load())
	}
}

type outageReader struct {
	fetches, commits atomic.Int64
	cancel           context.CancelFunc
}

func (r *outageReader) FetchMessage(ctx context.Context) (kafkago.Message, error) {
	if r.fetches.Add(1) == 1 {
		return kafkago.Message{}, errors.New("temporary broker outage")
	}
	return kafkago.Message{Value: []byte("message")}, nil
}
func (r *outageReader) CommitMessages(context.Context, ...kafkago.Message) error {
	if r.commits.Add(1) == 1 {
		return errors.New("temporary commit outage")
	}
	r.cancel()
	return nil
}
func (*outageReader) Close() error { return nil }

type successHandler struct{ calls atomic.Int64 }

func (h *successHandler) Handle(context.Context, []byte) error { h.calls.Add(1); return nil }

func TestStoreAndRouteHandlersDispatchReceiptEventsWithoutChatFanout(t *testing.T) {
	receipts := &successHandler{}
	store, _ := NewStoreHandlerWithReceipts(&fakeMessageStore{}, receipts, &fakeDLQ{})
	now := time.Now().UTC()
	payload, _ := event.EncodeReadAck(event.NewReadAck("read-1", now, event.ReadAckPayload{MessageID: 1, SessionID: 2, ReaderUserID: 3, AcknowledgedAt: now}))
	if err := store.Handle(context.Background(), payload); err != nil || receipts.calls.Load() != 1 {
		t.Fatalf("store receipt dispatch calls=%d err=%v", receipts.calls.Load(), err)
	}
	members := &fakeMembers{ids: []int64{1, 2}}
	stream := &fakeStream{}
	router, _ := NewRouteHandler(&fakeRoutes{}, members, stream, &fakeDLQ{}, 10)
	if err := router.Handle(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if members.calls != 0 || len(stream.items) != 0 {
		t.Fatalf("receipt request was fanned out: member calls=%d streams=%d", members.calls, len(stream.items))
	}
}

func TestConsumerRecoversFetchAndCommitOutagesWithoutRefetching(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := &outageReader{cancel: cancel}
	handler := &successHandler{}
	consumer, _ := NewConsumer(reader, handler, time.Millisecond, 2*time.Millisecond)
	if err := consumer.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if reader.fetches.Load() != 2 || reader.commits.Load() != 2 || handler.calls.Load() != 1 {
		t.Fatalf("fetches=%d commits=%d handles=%d", reader.fetches.Load(), reader.commits.Load(), handler.calls.Load())
	}
}

type fakeRoutes struct {
	routes map[int64]OnlineRoute
	err    error
}

func (r *fakeRoutes) Resolve(_ context.Context, userID int64) (OnlineRoute, bool, error) {
	if r.err != nil {
		return OnlineRoute{}, false, r.err
	}
	route, ok := r.routes[userID]
	return route, ok, nil
}

type fakeMembers struct {
	ids   []int64
	calls int
}

func (m *fakeMembers) MemberIDs(context.Context, int64) ([]int64, error) {
	m.calls++
	return m.ids, nil
}

type fakeStream struct {
	mu    sync.Mutex
	items []Delivery
	errAt int
}

func (s *fakeStream) Add(_ context.Context, item Delivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, item)
	if s.errAt > 0 && len(s.items) == s.errAt {
		return errors.New("Redis XADD failed")
	}
	return nil
}

func TestRouteHandlerSingleOnlineOfflineAndGroupBatching(t *testing.T) {
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{302: {UserID: 302, NodeID: "node-b", ConnectionID: "b-1"}, 303: {UserID: 303, NodeID: "node-c", ConnectionID: "c-1"}}}
	members := &fakeMembers{ids: []int64{301, 302, 303, 303}}
	stream := &fakeStream{}
	handler, _ := NewRouteHandler(routes, members, stream, &fakeDLQ{}, 10)
	single := event.NewMessage("event-single", "", "", time.Now().UTC(), testPayload())
	bytes, _ := event.EncodeMessage(single)
	if err := handler.Handle(context.Background(), bytes); err != nil {
		t.Fatal(err)
	}
	group := single
	group.EventID = "event-group"
	group.Payload.SessionType = 1
	group.Payload.ReceiverID = 0
	bytes, _ = event.EncodeMessage(group)
	if err := handler.Handle(context.Background(), bytes); err != nil {
		t.Fatal(err)
	}
	if members.calls != 1 || len(stream.items) != 3 || stream.items[0].NodeID != "node-b" {
		t.Fatalf("member calls=%d deliveries=%#v", members.calls, stream.items)
	}
}

func TestRouteHandlerXAddFailureReturnsRetryAndMayDuplicateEarlierEntry(t *testing.T) {
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{302: {NodeID: "b", ConnectionID: "b-1"}, 303: {NodeID: "c", ConnectionID: "c-1"}}}
	members := &fakeMembers{ids: []int64{302, 303}}
	stream := &fakeStream{errAt: 2}
	handler, _ := NewRouteHandler(routes, members, stream, &fakeDLQ{}, 10)
	messageEvent := event.NewMessage("event-group", "", "", time.Now().UTC(), testPayload())
	messageEvent.Payload.SessionType = 1
	messageEvent.Payload.ReceiverID = 0
	bytes, _ := event.EncodeMessage(messageEvent)
	if err := handler.Handle(context.Background(), bytes); err == nil {
		t.Fatal("XADD failure was swallowed")
	}
	stream.errAt = 0
	if err := handler.Handle(context.Background(), bytes); err != nil {
		t.Fatal(err)
	}
	if len(stream.items) != 4 || stream.items[0].MessageID != stream.items[2].MessageID {
		t.Fatalf("at-least-once duplicate was not observable: %#v", stream.items)
	}
}
