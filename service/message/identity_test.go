package message

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestReserveRejectsReplyOutsideConversationBeforeWriting(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, _ := NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT message_id FROM message WHERE message_id=\\? AND session_id=\\? AND session_type=\\?").
		WithArgs(int64(71), int64(50), int32(1)).WillReturnRows(sqlmock.NewRows([]string{"message_id"}))
	mock.ExpectRollback()
	proposed := event.MessageEvent{Payload: event.MessagePayload{ReplyMessageID: 71, SessionID: 50, SessionType: 1}}
	if _, _, err := store.ReserveIdentity(context.Background(), proposed, nil); !errors.Is(err, ErrInvalidReplyTarget) {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestIdentityCleanupRequiresCommittedMessageAndUsesBoundedBatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, _ := NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery("SELECT p.sender_id,p.client_message_id.*JOIN message").
		WithArgs(10).WillReturnRows(sqlmock.NewRows([]string{"sender_id", "client_message_id"}).AddRow(1, "stored"))
	mock.ExpectExec("DELETE FROM message_publish_identity.*AND EXISTS").
		WithArgs(int64(1), "stored", int64(1), "stored").WillReturnResult(sqlmock.NewResult(0, 1))
	removed, err := store.PruneStoredIdentities(context.Background(), 10)
	if err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type pruneStub struct {
	calls int
	count int64
}

func (s *pruneStub) PruneStoredIdentities(ctx context.Context, _ int) (int64, error) {
	s.calls++
	return s.count, ctx.Err()
}

func TestIdentityMaintenanceHasBoundedMultiBatchRounds(t *testing.T) {
	config := DefaultIdentityMaintenanceConfig()
	config.BatchSize = 10
	config.MaxBatches = 4
	store := &pruneStub{count: 10}
	removed, err := cleanIdentityRound(context.Background(), store, config)
	if err != nil || removed != 40 || store.calls != 4 {
		t.Fatalf("removed=%d calls=%d err=%v", removed, store.calls, err)
	}
	store = &pruneStub{count: 3}
	removed, err = cleanIdentityRound(context.Background(), store, config)
	if err != nil || removed != 3 || store.calls != 1 {
		t.Fatalf("partial batch: %d %d %v", removed, store.calls, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store = &pruneStub{count: 10}
	if _, err = cleanIdentityRound(ctx, store, config); err == nil || store.calls != 0 {
		t.Fatal("canceled round performed more work")
	}
	config.StatsInterval = time.Second
	if config.Validate() == nil {
		t.Fatal("high-frequency inventory scan allowed")
	}
}

func TestIdentityCleanupFailureIsReturned(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, _ := NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	failure := errors.New("database unavailable")
	mock.ExpectQuery("SELECT p.sender_id,p.client_message_id").WillReturnError(failure)
	if _, err := store.PruneStoredIdentities(context.Background(), 10); !errors.Is(err, failure) {
		t.Fatalf("err=%v", err)
	}
}
