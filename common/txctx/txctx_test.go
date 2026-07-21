package txctx_test

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestWithTransactionCommits(t *testing.T) {
	db, mock, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO audit").WithArgs("commit").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	conn := sqlx.NewSqlConnFromDB(db)
	err = txctx.WithTransaction(context.Background(), conn, func(ctx context.Context) error {
		session := txctx.GetSession(ctx)
		if session == nil {
			t.Fatal("transaction session was not added to context")
		}
		_, execErr := session.ExecCtx(ctx, "INSERT INTO audit(value) VALUES (?)", "commit")
		return execErr
	})
	testutil.NoError(t, err)
	testutil.NoError(t, mock.ExpectationsWereMet())
}

func TestWithTransactionRollsBackReturnedError(t *testing.T) {
	db, mock, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	wantErr := errors.New("business validation failed")
	mock.ExpectBegin()
	mock.ExpectRollback()

	conn := sqlx.NewSqlConnFromDB(db)
	err = txctx.WithTransaction(context.Background(), conn, func(context.Context) error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("transaction returned %v, want %v", err, wantErr)
	}
	testutil.NoError(t, mock.ExpectationsWereMet())
}

func TestNestedTransactionReusesSession(t *testing.T) {
	db, mock, err := sqlmock.New()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO audit").WithArgs("outer").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO audit").WithArgs("inner").WillReturnResult(sqlmock.NewResult(2, 1))
	mock.ExpectCommit()

	conn := sqlx.NewSqlConnFromDB(db)
	err = txctx.WithTransaction(context.Background(), conn, func(outerCtx context.Context) error {
		outerSession := txctx.GetSession(outerCtx)
		if _, execErr := outerSession.ExecCtx(outerCtx, "INSERT INTO audit(value) VALUES (?)", "outer"); execErr != nil {
			return execErr
		}
		return txctx.WithTransaction(outerCtx, conn, func(innerCtx context.Context) error {
			if txctx.GetSession(innerCtx) != outerSession {
				t.Fatal("nested transaction did not reuse the outer session")
			}
			_, execErr := txctx.GetSession(innerCtx).ExecCtx(innerCtx, "INSERT INTO audit(value) VALUES (?)", "inner")
			return execErr
		})
	})
	testutil.NoError(t, err)
	testutil.NoError(t, mock.ExpectationsWereMet())
}
