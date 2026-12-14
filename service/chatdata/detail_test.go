package chatdata

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestIndexMessageValidatesAndBindsExactlyOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conn := sqlx.NewSqlConnFromDB(db)
	ctx := context.Background()
	p := event.MessagePayload{MessageType: chatmsg.Rich, MessageID: 41, SenderID: 1, SessionID: 7, ClientMessageID: "cx", Content: `{"text":"false","revision":42}`}
	if err = IndexMessage(ctx, conn, p); !errors.Is(err, chatmsg.ErrInvalid) {
		t.Fatalf("ignored invalid event: %v", err)
	}
	f := &chatmsg.File{ID: strings.Repeat("a", 32), Name: "notes.txt", SHA256: strings.Repeat("1", 64), Size: 7, MIME: "application/octet-stream"}
	p.Content, err = chatmsg.Encode(chatmsg.Detail{File: f})
	if err != nil {
		t.Fatal(err)
	}
	bind := func() *sqlmock.ExpectedExec {
		return mock.ExpectExec("UPDATE chat_attachment SET message_id=").
			WithArgs(int64(41), f.ID, int64(1), int64(7), "cx", f.SHA256, f.Size, f.MIME, f.Name)
	}
	bind().WillReturnResult(sqlmock.NewResult(0, 0))
	if err = IndexMessage(ctx, conn, p); !errors.Is(err, chatmsg.ErrInvalid) {
		t.Fatalf("missing reservation: %v", err)
	}
	transient := errors.New("temporary storage outage")
	bind().WillReturnError(transient)
	if err = IndexMessage(ctx, conn, p); !errors.Is(err, transient) {
		t.Fatalf("retryable error classified incorrectly: %v", err)
	}
	bind().WillReturnResult(sqlmock.NewResult(0, 1))
	if err = IndexMessage(ctx, conn, p); err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishRejectsMissingMemberAndCommentInsideComment(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conn := sqlx.NewSqlConnFromDB(db)
	ctx := context.Background()
	p := event.MessagePayload{SessionType: 1, SessionID: 15, MessageType: chatmsg.Comment, SenderID: 9, ReplyMessageID: 42, Content: `{"text":"@A @B","mentions":["2","3"]}`}
	parent := func(count int) {
		mock.ExpectQuery("SELECT COUNT.*FROM message").WithArgs(int64(42), int64(15), chatmsg.Comment).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
	}
	parent(0)
	if err = ValidatePublish(ctx, conn, p); !errors.Is(err, chatmsg.ErrInvalid) {
		t.Fatalf("invalid root accepted: %v", err)
	}
	parent(1)
	mock.ExpectQuery("SELECT COUNT.*FROM user_session").WithArgs(int64(15), "2", "3").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	if err = ValidatePublish(ctx, conn, p); !errors.Is(err, chatmsg.ErrInvalid) {
		t.Fatalf("inactive member accepted: %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
