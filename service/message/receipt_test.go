package message

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/messagecursor"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type memoryReceiptStore struct {
	mu          sync.Mutex
	deliveries  map[[2]int64]DeliveryReceipt
	cursors     map[[2]int64]ReadCursor
	messageAt   map[int64]time.Time
	deliveryErr error
	readErr     error
	sessionType int32
	peerID      int64
}

func TestOldReadAckResultCorrelatesRequestWithoutRegressingPeerCursor(t *testing.T) {
	base := time.Now().UTC()
	store := &memoryReceiptStore{cursors: map[[2]int64]ReadCursor{}, messageAt: map[int64]time.Time{100: base, 120: base.Add(time.Second)}, peerID: 1}
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{1: {UserID: 1, NodeID: "n", ConnectionID: "a"}, 2: {UserID: 2, NodeID: "n", ConnectionID: "b"}}}
	stream := &fakeStream{}
	handler, _ := NewReceiptHandler(store, routes, stream, &fakeDLQ{})
	for _, id := range []int64{120, 100} {
		if err := handler.Handle(context.Background(), readEventBytes(t, id, 200, 2, base)); err != nil {
			t.Fatal(err)
		}
	}
	var peer, result struct {
		Type      string `json:"type"`
		MessageID int64  `json:"messageId"`
	}
	_ = json.Unmarshal([]byte(stream.items[2].EventJSON), &peer)
	_ = json.Unmarshal([]byte(stream.items[3].EventJSON), &result)
	if peer.MessageID != 120 || result.MessageID != 100 || result.Type != "read_ack_result" {
		t.Fatalf("peer=%+v result=%+v", peer, result)
	}
	if store.cursors[[2]int64{2, 200}].MessageID != 120 {
		t.Fatal("stored cursor regressed")
	}
}

func (s *memoryReceiptStore) RecordDelivery(_ context.Context, ack event.DeliveryAckPayload) (DeliveryReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deliveryErr != nil {
		return DeliveryReceipt{}, s.deliveryErr
	}
	key := [2]int64{ack.MessageID, ack.ReceiverUserID}
	if existing, ok := s.deliveries[key]; ok {
		return existing, nil
	}
	value := DeliveryReceipt{MessageID: ack.MessageID, SessionID: ack.SessionID, SenderID: 1, ReceiverUserID: ack.ReceiverUserID, DeliveredAt: ack.AcknowledgedAt}
	s.deliveries[key] = value
	return value, nil
}

func (s *memoryReceiptStore) AdvanceRead(_ context.Context, ack event.ReadAckPayload) (ReadCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readErr != nil {
		return ReadCursor{}, s.readErr
	}
	key := [2]int64{ack.ReaderUserID, ack.SessionID}
	candidate := ReadCursor{MessageID: ack.MessageID, SessionID: ack.SessionID, ReaderUserID: ack.ReaderUserID, PeerUserID: s.peerID, SessionType: s.sessionType, MessageCreatedAt: s.messageAt[ack.MessageID], ReadAt: ack.AcknowledgedAt}
	current, exists := s.cursors[key]
	if exists && !messagecursor.After(candidate.MessageCreatedAt, candidate.MessageID, current.MessageCreatedAt, current.MessageID) {
		return current, nil
	}
	s.cursors[key] = candidate
	return candidate, nil
}

func deliveryEventBytes(t *testing.T, messageID, sessionID, receiverID int64) []byte {
	t.Helper()
	now := time.Now().UTC()
	payload, err := event.EncodeDeliveryAck(event.NewDeliveryAck("delivery-test", now, event.DeliveryAckPayload{MessageID: messageID, SessionID: sessionID, ReceiverUserID: receiverID, AcknowledgedAt: now}))
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func readEventBytes(t *testing.T, messageID, sessionID, readerID int64, at time.Time) []byte {
	t.Helper()
	payload, err := event.EncodeReadAck(event.NewReadAck("read-test", at, event.ReadAckPayload{MessageID: messageID, SessionID: sessionID, ReaderUserID: readerID, AcknowledgedAt: at}))
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestDeliveryAckPersistsIdempotentlyAndRoutesOnlineSender(t *testing.T) {
	store := &memoryReceiptStore{deliveries: map[[2]int64]DeliveryReceipt{}}
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{1: {UserID: 1, NodeID: "node-a", ConnectionID: "a-1"}}}
	stream := &fakeStream{}
	handler, _ := NewReceiptHandler(store, routes, stream, &fakeDLQ{})
	payload := deliveryEventBytes(t, 100, 200, 2)
	if err := handler.Handle(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if err := handler.Handle(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if len(store.deliveries) != 1 || len(stream.items) != 2 {
		t.Fatalf("receipts=%d notifications=%d", len(store.deliveries), len(stream.items))
	}
	if stream.items[0].UserID != 1 || stream.items[0].MessageID != 100 {
		t.Fatalf("notification=%#v", stream.items[0])
	}
}

func TestReceiptNotificationFailureDoesNotBlockFollowingStoreEvent(t *testing.T) {
	ctx := context.Background()
	receipts := &memoryReceiptStore{deliveries: map[[2]int64]DeliveryReceipt{}}
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{1: {UserID: 1, NodeID: "node-a", ConnectionID: "a-1"}}}
	dlq := &fakeDLQ{}
	handler, _ := NewReceiptHandler(receipts, routes, &fakeStream{errAt: 1}, dlq)
	store := &fakeMessageStore{}
	consumer, _ := NewStoreHandlerWithReceipts(store, handler, dlq)
	if err := consumer.Handle(ctx, deliveryEventBytes(t, 100, 200, 2)); err != nil {
		t.Fatalf("persisted receipt must allow the consumer to advance: %v", err)
	}
	message := testPayload()
	payload, err := event.EncodeMessage(event.NewMessage("after-receipt", "", "", message.CreatedTime, message))
	if err != nil {
		t.Fatal(err)
	}
	if err := consumer.Handle(ctx, payload); err != nil || store.inserted != 1 || len(receipts.deliveries) != 1 {
		t.Fatalf("insertions=%d receipts=%d err=%v", store.inserted, len(receipts.deliveries), err)
	}
}

func TestConcurrentDeliveryAckCreatesOneReceiptAndOfflineStillSucceeds(t *testing.T) {
	store := &memoryReceiptStore{deliveries: map[[2]int64]DeliveryReceipt{}}
	handler, _ := NewReceiptHandler(store, &fakeRoutes{routes: map[int64]OnlineRoute{}}, &fakeStream{}, &fakeDLQ{})
	payload := deliveryEventBytes(t, 100, 200, 2)
	var wait sync.WaitGroup
	errorsSeen := make(chan error, 2)
	for range 2 {
		wait.Add(1)
		go func() { defer wait.Done(); errorsSeen <- handler.Handle(context.Background(), payload) }()
	}
	wait.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(store.deliveries) != 1 {
		t.Fatalf("duplicate receipts=%d", len(store.deliveries))
	}
}

func TestDeliveryAckBusinessRejectionsUseDLQ(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		code string
	}{
		{"non_receiver", ErrDeliveryAckForbidden, "DELIVERY_ACK_FORBIDDEN"},
		{"session_mismatch", ErrReceiptSessionMismatch, "SESSION_MISMATCH"},
		{"not_found", ErrReceiptMessageNotFound, "MESSAGE_NOT_FOUND"},
		{"group", ErrDeliveryAckUnsupported, "DELIVERY_ACK_UNSUPPORTED"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dlq := &fakeDLQ{}
			store := &memoryReceiptStore{deliveries: map[[2]int64]DeliveryReceipt{}, deliveryErr: test.err}
			handler, _ := NewReceiptHandler(store, &fakeRoutes{}, &fakeStream{}, dlq)
			if err := handler.Handle(context.Background(), deliveryEventBytes(t, 100, 200, 2)); err != nil {
				t.Fatal(err)
			}
			if len(dlq.entries) != 1 || dlq.entries[0].ErrorCode != test.code {
				t.Fatalf("DLQ=%#v", dlq.entries)
			}
		})
	}
}

func TestDeliveryAckBusinessRejectionReturnsExplicitAsyncError(t *testing.T) {
	dlq := &fakeDLQ{}
	store := &memoryReceiptStore{deliveries: map[[2]int64]DeliveryReceipt{}, deliveryErr: ErrDeliveryAckUnsupported}
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{2: {UserID: 2, NodeID: "node-b", ConnectionID: "b-1"}}}
	stream := &fakeStream{}
	handler, _ := NewReceiptHandler(store, routes, stream, dlq)
	if err := handler.Handle(context.Background(), deliveryEventBytes(t, 100, 200, 2)); err != nil {
		t.Fatal(err)
	}
	if len(stream.items) != 1 || stream.items[0].UserID != 2 || len(dlq.entries) != 1 {
		t.Fatalf("error result=%#v DLQ=%#v", stream.items, dlq.entries)
	}
	if err := event.ValidateRealtimeDelivery([]byte(stream.items[0].EventJSON), 100); err != nil {
		t.Fatal(err)
	}
}

func TestReadAckSingleAndGroupRoutingAndMonotonicConcurrency(t *testing.T) {
	base := time.Date(2026, 8, 18, 1, 0, 0, 0, time.UTC)
	store := &memoryReceiptStore{cursors: map[[2]int64]ReadCursor{}, messageAt: map[int64]time.Time{100: base, 120: base.Add(time.Millisecond)}, peerID: 1, sessionType: 0}
	routes := &fakeRoutes{routes: map[int64]OnlineRoute{1: {UserID: 1, NodeID: "node-a", ConnectionID: "a-1"}}}
	stream := &fakeStream{}
	handler, _ := NewReceiptHandler(store, routes, stream, &fakeDLQ{})

	var wait sync.WaitGroup
	for _, messageID := range []int64{100, 120} {
		wait.Add(1)
		go func(id int64) {
			defer wait.Done()
			_ = handler.Handle(context.Background(), readEventBytes(t, id, 200, 2, base.Add(time.Second)))
		}(messageID)
	}
	wait.Wait()
	if cursor := store.cursors[[2]int64{2, 200}]; cursor.MessageID != 120 {
		t.Fatalf("concurrent cursor=%d, want 120", cursor.MessageID)
	}
	if err := handler.Handle(context.Background(), readEventBytes(t, 100, 200, 2, base.Add(2*time.Second))); err != nil {
		t.Fatal(err)
	}
	if cursor := store.cursors[[2]int64{2, 200}]; cursor.MessageID != 120 {
		t.Fatalf("stale ACK regressed cursor=%d", cursor.MessageID)
	}
	if len(stream.items) != 3 {
		t.Fatalf("single read notifications=%d", len(stream.items))
	}

	groupStore := &memoryReceiptStore{cursors: map[[2]int64]ReadCursor{}, messageAt: map[int64]time.Time{100: base}, sessionType: 1}
	groupStream := &fakeStream{}
	groupHandler, _ := NewReceiptHandler(groupStore, routes, groupStream, &fakeDLQ{})
	if err := groupHandler.Handle(context.Background(), readEventBytes(t, 100, 300, 2, base)); err != nil {
		t.Fatal(err)
	}
	if groupStore.cursors[[2]int64{2, 300}].MessageID != 100 || len(groupStream.items) != 0 {
		t.Fatalf("group cursor=%#v fanout=%d", groupStore.cursors, len(groupStream.items))
	}
}

func TestReadAckNonMemberAndSessionMismatchAreRejected(t *testing.T) {
	for _, testErr := range []error{ErrReadAckForbidden, ErrReceiptSessionMismatch, ErrReceiptMessageNotFound, ErrReadAckUnsupported} {
		dlq := &fakeDLQ{}
		store := &memoryReceiptStore{cursors: map[[2]int64]ReadCursor{}, readErr: testErr}
		handler, _ := NewReceiptHandler(store, &fakeRoutes{}, &fakeStream{}, dlq)
		if err := handler.Handle(context.Background(), readEventBytes(t, 100, 200, 2, time.Now().UTC())); err != nil {
			t.Fatal(err)
		}
		if len(dlq.entries) != 1 {
			t.Fatalf("error=%v DLQ=%#v", testErr, dlq.entries)
		}
	}
}

func TestSQLReceiptStoreDeliveryValidationAndIdempotentInsert(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
	now := time.Now().UTC().Truncate(time.Millisecond)
	columns := []string{"message_id", "sender_id", "receiver_id", "session_id", "session_type", "created_time"}
	mock.ExpectQuery("SELECT message_id.*FROM message").WithArgs(int64(100)).WillReturnRows(sqlmock.NewRows(columns).AddRow(100, 1, 2, 200, 0, now))
	mock.ExpectExec("INSERT INTO message_delivery_receipt").WithArgs(int64(100), int64(2), now).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT delivered_at").WithArgs(int64(100), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"delivered_at"}).AddRow(now))
	receipt, err := store.RecordDelivery(context.Background(), event.DeliveryAckPayload{MessageID: 100, SessionID: 200, ReceiverUserID: 2, AcknowledgedAt: now})
	if err != nil || receipt.SenderID != 1 || !receipt.DeliveredAt.Equal(now) {
		t.Fatalf("receipt=%#v err=%v", receipt, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLReceiptStoreRejectsInvalidDeliveryAcks(t *testing.T) {
	now := time.Now().UTC()
	columns := []string{"message_id", "sender_id", "receiver_id", "session_id", "session_type", "created_time"}
	for _, test := range []struct {
		name string
		row  *sqlmock.Rows
		err  error
	}{
		{"session_mismatch", sqlmock.NewRows(columns).AddRow(100, 1, 2, 201, 0, now), ErrReceiptSessionMismatch},
		{"non_receiver", sqlmock.NewRows(columns).AddRow(100, 1, 3, 200, 0, now), ErrDeliveryAckForbidden},
		{"sender_self_ack", sqlmock.NewRows(columns).AddRow(100, 2, 2, 200, 0, now), ErrDeliveryAckForbidden},
		{"group_unsupported", sqlmock.NewRows(columns).AddRow(100, 1, nil, 200, 1, now), ErrDeliveryAckUnsupported},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, _ := sqlmock.New()
			defer db.Close()
			store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
			mock.ExpectQuery("SELECT message_id.*FROM message").WithArgs(int64(100)).WillReturnRows(test.row)
			_, err := store.RecordDelivery(context.Background(), event.DeliveryAckPayload{MessageID: 100, SessionID: 200, ReceiverUserID: 2, AcknowledgedAt: now})
			if !errors.Is(err, test.err) {
				t.Fatalf("error=%v, want %v", err, test.err)
			}
		})
	}
	t.Run("message_not_found", func(t *testing.T) {
		db, mock, _ := sqlmock.New()
		defer db.Close()
		store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
		mock.ExpectQuery("SELECT message_id.*FROM message").WithArgs(int64(100)).WillReturnError(sqlx.ErrNotFound)
		_, err := store.RecordDelivery(context.Background(), event.DeliveryAckPayload{MessageID: 100, SessionID: 200, ReceiverUserID: 2, AcknowledgedAt: now})
		if !errors.Is(err, ErrReceiptMessageNotFound) {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestSQLReceiptStoreReadCursorUsesLockedCompositeOrder(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
	targetTime := time.Date(2026, 8, 18, 1, 0, 0, 2_000_000, time.UTC)
	currentTime := targetTime.Add(-time.Millisecond)
	readAt := targetTime.Add(time.Second)
	messageColumns := []string{"message_id", "sender_id", "receiver_id", "session_id", "session_type", "created_time"}
	mock.ExpectQuery("SELECT message_id.*FROM message").WithArgs(int64(120)).WillReturnRows(sqlmock.NewRows(messageColumns).AddRow(120, 1, 2, 200, 0, targetTime))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT last_read_message_id.*FOR UPDATE").WithArgs(int64(2), int64(200)).WillReturnRows(sqlmock.NewRows([]string{"last_read_message_id", "last_read_message_created_time", "last_read_time"}).AddRow(100, currentTime, currentTime))
	mock.ExpectExec("UPDATE user_session SET last_read_message_id").WithArgs(int64(120), targetTime, readAt, int64(2), int64(200)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	cursor, err := store.AdvanceRead(context.Background(), event.ReadAckPayload{MessageID: 120, SessionID: 200, ReaderUserID: 2, AcknowledgedAt: readAt})
	if err != nil || cursor.MessageID != 120 || cursor.PeerUserID != 1 {
		t.Fatalf("cursor=%#v err=%v", cursor, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLReceiptStoreReadCursorDoesNotRegress(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
	targetTime := time.Date(2026, 8, 18, 1, 0, 0, 0, time.UTC)
	currentTime := targetTime.Add(time.Millisecond)
	readAt := currentTime.Add(time.Second)
	messageColumns := []string{"message_id", "sender_id", "receiver_id", "session_id", "session_type", "created_time"}
	mock.ExpectQuery("SELECT message_id.*FROM message").WithArgs(int64(100)).WillReturnRows(sqlmock.NewRows(messageColumns).AddRow(100, 1, 2, 200, 0, targetTime))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT last_read_message_id.*FOR UPDATE").WithArgs(int64(2), int64(200)).WillReturnRows(sqlmock.NewRows([]string{"last_read_message_id", "last_read_message_created_time", "last_read_time"}).AddRow(120, currentTime, readAt))
	mock.ExpectCommit()
	cursor, err := store.AdvanceRead(context.Background(), event.ReadAckPayload{MessageID: 100, SessionID: 200, ReaderUserID: 2, AcknowledgedAt: readAt.Add(time.Second)})
	if err != nil || cursor.MessageID != 120 || !cursor.MessageCreatedAt.Equal(currentTime) {
		t.Fatalf("cursor=%#v err=%v", cursor, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLReceiptStoreRejectsNonMember(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT message_id.*FROM message").WillReturnRows(sqlmock.NewRows([]string{"message_id", "sender_id", "receiver_id", "session_id", "session_type", "created_time"}).AddRow(100, 1, sql.NullInt64{}, 200, 1, now))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT last_read_message_id.*FOR UPDATE").WillReturnError(sqlx.ErrNotFound)
	mock.ExpectRollback()
	_, err := store.AdvanceRead(context.Background(), event.ReadAckPayload{MessageID: 100, SessionID: 200, ReaderUserID: 9, AcknowledgedAt: now})
	if !errors.Is(err, ErrReadAckForbidden) {
		t.Fatalf("error=%v", err)
	}
}

func TestSQLReceiptStoreRejectsReadMessageSessionMismatch(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	store, _ := NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT message_id.*FROM message").WillReturnRows(sqlmock.NewRows([]string{"message_id", "sender_id", "receiver_id", "session_id", "session_type", "created_time"}).AddRow(100, 1, 2, 201, 0, now))
	_, err := store.AdvanceRead(context.Background(), event.ReadAckPayload{MessageID: 100, SessionID: 200, ReaderUserID: 2, AcknowledgedAt: now})
	if !errors.Is(err, ErrReceiptSessionMismatch) {
		t.Fatalf("error=%v", err)
	}
}
