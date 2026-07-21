package redpacket

import (
	"context"
	"database/sql"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"testing"
	"time"
)

type sequenceIDs struct{ next int64 }

func (i *sequenceIDs) NextID() int64 { i.next++; return i.next }
func newRPStore(t *testing.T) (*Store, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlx.DisableLog()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	store, _ := NewStore(sqlx.NewSqlConnFromDB(db), &sequenceIDs{next: 100})
	fixed := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return fixed }
	return store, mock, func() { _ = db.Close() }
}
func sendRequest() SendRequest {
	return SendRequest{SenderID: 1, SessionID: 9, ReceiverID: 2, SessionType: 0, ClientRequestID: "request-1", Wrapper: "good luck", Kind: TypeNormal, TotalAmount: 5, TotalCount: 2, ExpiresTime: time.Date(2026, 7, 23, 0, 0, 0, 0, time.UTC)}
}
func expectSendPrefix(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT red_packet_id,message_id").WithArgs(int64(1), "request-1").WillReturnError(sql.ErrNoRows)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM user_session").WithArgs(int64(1), int64(9)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM user_session").WithArgs(int64(2), int64(9)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec("UPDATE user_balance SET balance=balance-").WithArgs(int64(5), int64(1), int64(5)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO red_packet").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO balance_log").WillReturnResult(sqlmock.NewResult(0, 1))
}
func TestSendCommitsBalancePacketLedgerAndOutboxTogether(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	expectSendPrefix(mock)
	mock.ExpectExec("INSERT INTO outbox_event").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	result, err := store.Send(context.Background(), sendRequest(), []int64{3, 2})
	if err != nil || !result.Created || result.RedPacketID != 101 || result.MessageID != 102 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestSendOutboxFailureRollsBackEveryMoneyWrite(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	want := errors.New("outbox down")
	expectSendPrefix(mock)
	mock.ExpectExec("INSERT INTO outbox_event").WillReturnError(want)
	mock.ExpectRollback()
	if _, err := store.Send(context.Background(), sendRequest(), []int64{3, 2}); !errors.Is(err, want) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestSettlementTransactionAndDuplicateDoNotDoubleCredit(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	received := time.Now().UTC()
	columns := []string{"red_packet_id", "sender_id", "session_id", "message_id", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time", "created_time"}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 9, 8, 5, 2, 0, 0, 0, 0, 0, received.Add(time.Hour), received))
	mock.ExpectExec("INSERT IGNORE INTO red_packet_receive").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE user_balance SET balance=balance\\+").WithArgs(int64(2), int64(3)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO balance_log").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE red_packet SET received_count").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	payload := event.RedPacketClaimedPayload{ClaimID: "claim", RedPacketID: 7, ReceiverID: 3, Amount: 2, ReceivedAt: received}
	if err := store.SettleClaim(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 9, 8, 5, 2, 2, 1, 0, 0, 1, received.Add(time.Hour), received))
	mock.ExpectExec("INSERT IGNORE INTO red_packet_receive").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT amount FROM red_packet_receive").WithArgs(int64(7), int64(3)).WillReturnRows(sqlmock.NewRows([]string{"amount"}).AddRow(2))
	mock.ExpectCommit()
	if err := store.SettleClaim(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestSettlementFailureRollsBackReceiveAndCredit(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	received := time.Now().UTC()
	columns := []string{"red_packet_id", "sender_id", "session_id", "message_id", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time", "created_time"}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 9, 8, 5, 1, 0, 0, 0, 0, 0, received.Add(time.Hour), received))
	mock.ExpectExec("INSERT IGNORE INTO red_packet_receive").WillReturnResult(sqlmock.NewResult(0, 1))
	want := errors.New("balance storage unavailable")
	mock.ExpectExec("UPDATE user_balance SET balance=balance\\+").WillReturnError(want)
	mock.ExpectRollback()
	if err := store.SettleClaim(context.Background(), event.RedPacketClaimedPayload{ClaimID: "claim", RedPacketID: 7, ReceiverID: 3, Amount: 5, ReceivedAt: received}); !errors.Is(err, want) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestLastSettlementConditionallyCompletesPacket(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	received := time.Now().UTC()
	columns := []string{"red_packet_id", "sender_id", "session_id", "message_id", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time", "created_time"}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 9, 8, 5, 1, 0, 0, 0, 0, 4, received.Add(time.Hour), received))
	mock.ExpectExec("INSERT IGNORE INTO red_packet_receive").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE user_balance SET balance=balance\\+").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO balance_log").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE red_packet SET received_count").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.SettleClaim(context.Background(), event.RedPacketClaimedPayload{ClaimID: "claim", RedPacketID: 7, ReceiverID: 3, Amount: 5, ReceivedAt: received}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestExpirationHasSingleRefundBusinessEffect(t *testing.T) {
	store, mock, cleanup := newRPStore(t)
	defer cleanup()
	now := time.Now().UTC()
	columns := []string{"red_packet_id", "sender_id", "total_amount", "total_count", "received_amount", "received_count", "refunded_amount", "status", "version", "expires_time"}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 10, 2, 4, 1, 0, 0, 1, now.Add(-time.Second)))
	mock.ExpectExec("UPDATE user_balance SET balance=balance\\+").WithArgs(int64(6), int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO balance_log").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE red_packet SET status=2").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	refund, err := store.Expire(context.Background(), 7, now)
	if err != nil || refund != 6 {
		t.Fatalf("refund=%d err=%v", refund, err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM red_packet WHERE red_packet_id=\\? FOR UPDATE").WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 1, 10, 2, 4, 1, 6, 2, 2, now.Add(-time.Second)))
	mock.ExpectCommit()
	refund, err = store.Expire(context.Background(), 7, now)
	if err != nil || refund != 0 {
		t.Fatalf("repeat refund=%d err=%v", refund, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
