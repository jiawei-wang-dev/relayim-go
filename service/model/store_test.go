package model_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/service/model"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestAdvanceSessionACKUsesTransactionAndCannotReportRegression(t *testing.T) {
	db, mock, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	conn := sqlx.NewSqlConnFromDB(db)
	store, err := model.NewStore(conn)
	testutil.NoError(t, err)

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE user_session").
		WithArgs(int64(200), sqlmock.AnyArg(), int64(10), int64(20), int64(200)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE user_session").
		WithArgs(int64(100), sqlmock.AnyArg(), int64(10), int64(20), int64(100)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	err = txctx.WithTransaction(context.Background(), conn, func(ctx context.Context) error {
		advanced, updateErr := store.AdvanceSessionACK(ctx, 10, 20, 200, time.Now())
		if updateErr != nil || !advanced {
			return errors.New("forward ACK was not applied")
		}
		advanced, updateErr = store.AdvanceSessionACK(ctx, 10, 20, 100, time.Now())
		if updateErr != nil || advanced {
			return errors.New("regressing ACK was reported as applied")
		}
		return nil
	})
	testutil.NoError(t, err)
	testutil.NoError(t, mock.ExpectationsWereMet())
}

func TestLockPendingOutboxRequiresTransaction(t *testing.T) {
	db, _, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store, err := model.NewStore(sqlx.NewSqlConnFromDB(db))
	testutil.NoError(t, err)
	_, err = store.LockPendingOutbox(context.Background(), time.Now(), 10)
	if !errors.Is(err, model.ErrTransactionRequired) {
		t.Fatalf("got %v, want transaction-required error", err)
	}
}

func TestInsertDeadLetterRejectsSensitiveErrorText(t *testing.T) {
	db, _, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store, err := model.NewStore(sqlx.NewSqlConnFromDB(db))
	testutil.NoError(t, err)
	err = store.InsertDeadLetter(context.Background(), &generated.DeadLetterEvent{
		PayloadDigest: string(make([]byte, 64)),
		ErrorMessage:  "token=do-not-store",
	})
	if !errors.Is(err, model.ErrUnsafeDeadLetter) {
		t.Fatalf("got %v, want unsafe-dead-letter error", err)
	}
}

func TestInsertDeadLetterRejectsNonHexDigest(t *testing.T) {
	db, _, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store, err := model.NewStore(sqlx.NewSqlConnFromDB(db))
	testutil.NoError(t, err)
	err = store.InsertDeadLetter(context.Background(), &generated.DeadLetterEvent{
		PayloadDigest: strings.Repeat("z", 64),
		ErrorMessage:  "delivery failed",
	})
	if !errors.Is(err, model.ErrUnsafeDeadLetter) {
		t.Fatalf("got %v, want unsafe-dead-letter error", err)
	}
}
