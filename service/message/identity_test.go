package message

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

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
