package schema_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/service/offline"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func assertSummaryPaginationAndReadWindow(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	for i := 0; i < 105; i++ {
		session := 20000 + i
		if _, err := db.ExecContext(ctx, `INSERT INTO session(session_id,name,type) VALUES(?,'paged',1)`, session); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO user_session(user_id,session_id,role) VALUES(19999,?,0)`, session); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO message(message_id,sender_id,session_id,type,content,session_type) VALUES(?,19998,?,1,'paged',1)`, 30000+i, session); err != nil {
			t.Fatal(err)
		}
	}
	repository, _ := offline.NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	service, _ := offline.NewService(repository, offline.CacheFallback{})
	first, err := service.SummaryPage(ctx, 19999, 0, 100)
	if err != nil || len(first.Items) != 100 || !first.HasMore {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	last, err := service.SummaryPage(ctx, 19999, first.NextSessionID, 100)
	if err != nil || len(last.Items) != 5 || last.HasMore || last.Items[0].SessionID != 20100 {
		t.Fatalf("last=%+v err=%v", last, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO session(session_id,name,type) VALUES(16100,'read window',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO user_session(user_id,session_id,role) VALUES(16101,16100,0),(16102,16100,0)`); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 45; i++ {
		if _, err := db.ExecContext(ctx, `INSERT INTO message(message_id,sender_id,receiver_id,session_id,type,content,session_type,created_time) VALUES(?,16101,16102,16100,1,'own prefix',0,?)`, 17000+i, base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message(message_id,sender_id,receiver_id,session_id,type,content,session_type,created_time) VALUES(16000,16102,16101,16100,1,'first unread',0,?),(18000,16101,16102,16100,1,'context after',0,?)`, base.Add(time.Minute), base.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, position, err := service.ReadWindow(ctx, 16101, 16100, 40)
	if err != nil || position.MessageID != 0 || len(rows) != 2 || rows[0].Message.MessageId != 16000 || rows[1].Message.MessageId != 18000 {
		t.Fatalf("window=%+v position=%+v err=%v", rows, position, err)
	}
	if _, _, err := service.ReadWindow(ctx, 19997, 16100, 40); err == nil {
		t.Fatal("nonmember read window exposed")
	}
	var read, ack int64
	if err := db.QueryRowContext(ctx, `SELECT last_read_message_id,last_ack_message_id FROM user_session WHERE user_id=16101 AND session_id=16100`).Scan(&read, &ack); err != nil || read != 0 || ack != 0 {
		t.Fatalf("read-only endpoint mutated cursors: read=%d ack=%d err=%v", read, ack, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE user_session SET last_read_message_id=16000,last_read_message_created_time=? WHERE user_id=16101 AND session_id=16100`, base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message(message_id,sender_id,receiver_id,session_id,type,content,session_type,created_time) VALUES(15000,16102,16101,16100,1,'smaller ID, later unread',0,?)`, base.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, position, err = service.ReadWindow(ctx, 16101, 16100, 40)
	if err != nil || position.MessageID != 16000 || len(rows) != 1 || rows[0].Message.MessageId != 15000 {
		t.Fatalf("positioned window=%+v position=%+v err=%v", rows, position, err)
	}
}

func assertSocialFriendList(t *testing.T, ctx context.Context, db *sql.DB) {
	if _, err := db.ExecContext(ctx, `INSERT INTO user(user_id,password,nickname) VALUES(48001,'test-only','owner'),(48002,'test-only','literal_%!\\name'),(48003,'test-only','other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO friend(user_id,friend_id,status) VALUES(48001,48002,0),(48001,48003,0)`); err != nil {
		t.Fatal(err)
	}
	store, _ := social.NewSocialStore(sqlx.NewSqlConnFromDB(db))
	for _, query := range []string{"", "_%!"} {
		rows, err := store.ListFriends(ctx, 48001, query, 0, 100)
		want := 2
		if query != "" {
			want = 1
		}
		if err != nil || len(rows) != want {
			t.Fatalf("friend list query=%q rows=%d err=%v", query, len(rows), err)
		}
	}
}
