package offline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestSQLRepositoryHistorySessionDerivesUniqueSinglePeer(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	repository, _ := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery("SELECT s.type AS session_type.*LIMIT 2").WithArgs(int64(1), int64(1), int64(9)).WillReturnRows(sqlmock.NewRows([]string{"session_type", "peer_user_id"}).AddRow(0, 2))
	session, err := repository.HistorySession(context.Background(), 1, 9)
	if err != nil || session.SessionType != 0 || session.PeerUserID != 2 {
		t.Fatalf("session=%#v err=%v", session, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLSummaryHandlesUnsetReadTimeAndKeepsOfflineCountSeparate(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	repository, _ := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery("SELECT us.session_id,m.message_id AS last_message_id").WithArgs(int64(1), 100).
		WillReturnRows(sqlmock.NewRows([]string{"session_id", "last_message_id", "content", "message_type", "created_time", "unread", "last_read_message_id", "last_read_message_created_time", "unread_message_count"}).AddRow(9, 100, "summary", 1, time.Now().UTC(), 0, 0, nil, 20))
	rows, err := repository.Summaries(context.Background(), 1, 100)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	if rows[0].LastReadMessageCreatedTime != nil || rows[0].LastReadMessageID != 0 || rows[0].Unread != 0 || rows[0].UnreadMessageCount != 20 {
		t.Fatalf("summary=%+v", rows[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLRepositoryHistorySessionAllowsGroupAndRejectsAmbiguousSingle(t *testing.T) {
	for _, test := range []struct {
		name        string
		sessionType int32
		wantErr     error
	}{
		{name: "group", sessionType: 1},
		{name: "ambiguous_single", sessionType: 0, wantErr: ErrSingleSessionInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, _ := sqlmock.New()
			defer db.Close()
			repository, _ := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
			rows := sqlmock.NewRows([]string{"session_type", "peer_user_id"}).AddRow(test.sessionType, 2).AddRow(test.sessionType, 3)
			mock.ExpectQuery("SELECT s.type AS session_type.*LIMIT 2").WillReturnRows(rows)
			_, err := repository.HistorySession(context.Background(), 1, 9)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error=%v want=%v", err, test.wantErr)
			}
		})
	}
}

func TestSQLRepositoryDeliveryReceiptsUsesOneBatchQuery(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	repository, _ := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.ExpectQuery("SELECT message_id,delivered_at FROM message_delivery_receipt.*message_id IN \\(\\?,\\?,\\?\\)").WithArgs(int64(2), int64(10), int64(11), int64(12)).WillReturnRows(sqlmock.NewRows([]string{"message_id", "delivered_at"}).AddRow(10, now).AddRow(12, now.Add(time.Second)))
	receipts, err := repository.DeliveryReceipts(context.Background(), 2, []int64{10, 11, 12})
	if err != nil || len(receipts) != 2 || !receipts[10].DeliveredAt.Equal(now) {
		t.Fatalf("receipts=%#v err=%v", receipts, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLRepositoryDeliveryReceiptFailureIsReturned(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	repository, _ := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	databaseErr := errors.New("database unavailable")
	mock.ExpectQuery("SELECT message_id,delivered_at FROM message_delivery_receipt").WillReturnError(databaseErr)
	_, err := repository.DeliveryReceipts(context.Background(), 2, []int64{10})
	if !errors.Is(err, databaseErr) {
		t.Fatalf("error=%v", err)
	}
}

func TestSQLRepositoryReadCursorDistinguishesUnsetAndDatabaseFailure(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, test := range []struct {
		name    string
		row     *sqlmock.Rows
		rowErr  error
		has     bool
		wantID  int64
		wantErr error
	}{
		{name: "set", row: sqlmock.NewRows([]string{"last_read_message_id", "last_read_message_created_time"}).AddRow(100, now), has: true, wantID: 100},
		{name: "unset", row: sqlmock.NewRows([]string{"last_read_message_id", "last_read_message_created_time"}).AddRow(0, nil)},
		{name: "database_failure", rowErr: errors.New("database unavailable"), wantErr: errors.New("database unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, _ := sqlmock.New()
			defer db.Close()
			repository, _ := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
			expectation := mock.ExpectQuery("SELECT last_read_message_id,last_read_message_created_time").WithArgs(int64(2), int64(9))
			if test.rowErr != nil {
				expectation.WillReturnError(test.rowErr)
			} else {
				expectation.WillReturnRows(test.row)
			}
			position, has, err := repository.ReadCursor(context.Background(), 2, 9)
			if test.wantErr != nil {
				if err == nil {
					t.Fatal("database failure was swallowed")
				}
				return
			}
			if err != nil || has != test.has || position.MessageID != test.wantID {
				t.Fatalf("position=%#v has=%v err=%v", position, has, err)
			}
		})
	}
}
