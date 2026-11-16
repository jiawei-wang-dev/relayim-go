package schema_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	messageService "github.com/jiawei-wang-dev/relayim-go/service/message"
	"github.com/jiawei-wang-dev/relayim-go/service/offline"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func assertMessageTimeReplay(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	store, _ := messageService.NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	for index, nanos := range []int{123499000, 123500000, 123800000, 999800000} {
		payload := event.MessagePayload{MessageID: int64(11000 + index), ClientMessageID: fmt.Sprintf("legacy-time-%d", index), SessionID: 11000, SenderID: 11001, ReceiverID: 11002, MessageType: 1, Content: "legacy replay", CreatedTime: time.Date(2026, 11, 16, 0, 0, 0, nanos, time.UTC)}
		// Reproduce a pre-fix insert, letting real MySQL choose DATETIME(3)
		// rounding. Replaying this same event used to produce a false conflict.
		_, err := db.ExecContext(ctx, `INSERT INTO message(message_id,sender_id,receiver_id,session_id,client_message_id,type,content,session_type,created_time) VALUES(?,?,?,?,?,1,?,0,?)`, payload.MessageID, payload.SenderID, payload.ReceiverID, payload.SessionID, payload.ClientMessageID, payload.Content, payload.CreatedTime)
		if err != nil {
			t.Fatal(err)
		}
		if inserted, err := store.InsertIdempotent(ctx, payload); err != nil || inserted {
			t.Fatalf("legacy replay nanos=%d inserted=%v err=%v", nanos, inserted, err)
		}
		payload.MessageID += 100
		payload.ClientMessageID = fmt.Sprintf("canonical-time-%d", index)
		if inserted, err := store.InsertIdempotent(ctx, payload); err != nil || !inserted {
			t.Fatalf("new insert=%v err=%v", inserted, err)
		}
		var stored time.Time
		if err := db.QueryRowContext(ctx, `SELECT created_time FROM message WHERE message_id=?`, payload.MessageID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if !stored.Equal(event.MessageTime(payload.CreatedTime)) {
			t.Fatalf("stored=%v expected=%v", stored, event.MessageTime(payload.CreatedTime))
		}
		if inserted, err := store.InsertIdempotent(ctx, payload); err != nil || inserted {
			t.Fatalf("new replay=%v err=%v", inserted, err)
		}
	}
}

func assertOwnReadSummaries(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	conn := sqlx.NewSqlConnFromDB(db)
	store, _ := messageService.NewSQLMessageStore(conn)
	receipts, _ := messageService.NewSQLReceiptStore(conn)
	repository, _ := offline.NewSQLRepository(conn)
	base := time.Date(2026, 11, 16, 0, 0, 0, 124000000, time.UTC)
	for _, session := range []struct {
		id   int64
		kind int
	}{{12500, 0}, {12600, 1}} {
		if _, err := db.ExecContext(ctx, `INSERT INTO session(session_id,name,type) VALUES(?, 'summary test', ?)`, session.id, session.kind); err != nil {
			t.Fatal(err)
		}
		for _, user := range []int64{12501, 12502} {
			if _, err := db.ExecContext(ctx, `INSERT INTO user_session(user_id,session_id,role) VALUES(?,?,0)`, user, session.id); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, row := range []struct {
		id, sender, receiver, session int64
		kind                          int32
		later                         bool
	}{
		{13010, 12502, 12501, 12500, 0, false}, {13020, 12501, 12502, 12500, 0, false},
		{13030, 12502, 12501, 12500, 0, false}, {13005, 12502, 12501, 12500, 0, true},
		{14001, 12502, 0, 12600, 1, false}, {14002, 12501, 0, 12600, 1, false}, {14003, 12503, 0, 12600, 1, false},
	} {
		created := base
		if row.later {
			created = created.Add(time.Millisecond)
		}
		if _, err := store.InsertIdempotent(ctx, event.MessagePayload{MessageID: row.id, SenderID: row.sender, ReceiverID: row.receiver, SessionID: row.session, SessionType: row.kind, MessageType: 1, Content: "summary", CreatedTime: created}); err != nil {
			t.Fatal(err)
		}
	}
	advance := func(session, message int64) {
		t.Helper()
		if _, err := receipts.AdvanceRead(ctx, event.ReadAckPayload{SessionID: session, MessageID: message, ReaderUserID: 12501, AcknowledgedAt: base.Add(time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	advance(12500, 13010)
	advance(12600, 14001)
	if _, err := repository.AdvanceACK(ctx, 12501, 12500, 13005); err != nil {
		t.Fatal(err)
	}
	rows, err := repository.Summaries(ctx, 12501, 100)
	if err != nil {
		t.Fatal(err)
	}
	bySession := make(map[int64]offline.Summary)
	for _, row := range rows {
		bySession[row.SessionID] = row
	}
	single, group := bySession[12500], bySession[12600]
	if single.Unread != 0 || single.UnreadMessageCount != 2 || single.LastReadMessageID != 13010 || single.LastReadMessageCreatedTime == nil || !single.LastReadMessageCreatedTime.Equal(base) || single.LastMessageID != 13005 {
		t.Fatalf("single sync/read/order separation: %+v", single)
	}
	if group.Unread != 3 || group.UnreadMessageCount != 1 || group.LastReadMessageID != 14001 {
		t.Fatalf("group independent cursor: %+v", group)
	}
	peerRows, err := repository.Summaries(ctx, 12502, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range peerRows {
		if row.SessionID == 12600 && (row.UnreadMessageCount != 2 || row.LastReadMessageID != 0 || row.LastReadMessageCreatedTime != nil) {
			t.Fatalf("peer cursor leaked: %+v", row)
		}
	}
	advance(12500, 13005)
	rows, err = repository.Summaries(ctx, 12501, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.SessionID == 12500 && (row.UnreadMessageCount != 0 || row.Unread != 0) {
			t.Fatalf("read completion changed sync or retained unread: %+v", row)
		}
	}
	if rows, err := repository.Summaries(ctx, 12599, 100); err != nil || len(rows) != 0 {
		t.Fatalf("nonmember summaries=%v err=%v", rows, err)
	}
}
