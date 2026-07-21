package model

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func testStore(t *testing.T) (*Store, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(sqlx.NewSqlConnFromDB(db))
	if err != nil {
		t.Fatal(err)
	}
	return store, mock, func() { _ = db.Close() }
}
func testUser() *User {
	now := time.Now().UTC()
	return &User{UserID: 1, Email: sql.NullString{String: "u@example.com", Valid: true}, PasswordHash: "hash", Nickname: "user", Gender: 2, State: 0, CreatedTime: now, UpdatedTime: now}
}
func TestCreateUserAndBalanceCommitsTogether(t *testing.T) {
	store, mock, closeDB := testStore(t)
	defer closeDB()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO user")).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO user_balance")).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := store.CreateUserAndBalance(context.Background(), testUser()); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestCreateUserAndBalanceRollsBackOnBalanceFailure(t *testing.T) {
	store, mock, closeDB := testStore(t)
	defer closeDB()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO user")).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO user_balance")).WillReturnError(errors.New("balance unavailable"))
	mock.ExpectRollback()
	if err := store.CreateUserAndBalance(context.Background(), testUser()); err == nil {
		t.Fatal("expected transaction failure")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestDuplicateAccountClassification(t *testing.T) {
	err := classifyDuplicate(&mysql.MySQLError{Number: 1062, Message: "duplicate"})
	if !errors.Is(err, ErrDuplicateAccount) {
		t.Fatalf("error=%v", err)
	}
}
