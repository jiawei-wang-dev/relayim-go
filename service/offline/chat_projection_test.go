package offline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestChatProjectionAppliesToAllCopiesAndFailsClosed(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo, err := NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	if err != nil {
		t.Fatal(err)
	}
	const body = `{"revision":1,"recalled":true}`
	stamp := time.Now().UTC()
	rows := []generated.Message{{MessageId: 9, Content: "old", CreatedTime: stamp}, {MessageId: 7, Content: "ok"}, {MessageId: 9, Content: "cached", CreatedTime: stamp}}
	const query = "SELECT message_id,message_type,content FROM chat_revision WHERE session_id="
	mock.ExpectQuery(query).WithArgs(int64(5), int64(9), int64(7), int64(9)).WillReturnRows(
		sqlmock.NewRows([]string{"message_id", "message_type", "content"}).AddRow(9, 4, body))
	if err = repo.Project(context.Background(), 5, rows); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 2} {
		if rows[i].Type != 4 || rows[i].Content != body || rows[i].CreatedTime != stamp || rows[i].MessageId != 9 {
			t.Fatal("stale row or position mutation")
		}
	}
	if rows[1].Content != "ok" {
		t.Fatal("mutated unrelated message")
	}
	sentinel := errors.New("lookup failed")
	mock.ExpectQuery(query).WithArgs(int64(5), int64(7)).WillReturnError(sentinel)
	if err = repo.Project(context.Background(), 5, rows[1:2]); !errors.Is(err, sentinel) {
		t.Fatalf("projection failure ignored: %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
