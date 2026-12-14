package message

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/service/chatdata"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var ErrMessageIdentityConflict = errors.New("stored message identity conflicts with canonical event")

type StoredMessage struct {
	MessageID       int64          `db:"message_id"`
	SenderID        int64          `db:"sender_id"`
	ReceiverID      sql.NullInt64  `db:"receiver_id"`
	SessionID       int64          `db:"session_id"`
	ClientMessageID sql.NullString `db:"client_message_id"`
	MessageType     int32          `db:"type"`
	Content         string         `db:"content"`
	ReplyMessageID  sql.NullInt64  `db:"reply_id"`
	SessionType     int32          `db:"session_type"`
	CreatedTime     time.Time      `db:"created_time"`
}

type MessageStore interface {
	InsertIdempotent(context.Context, event.MessagePayload) (bool, error)
}

type SQLMessageStore struct{ conn sqlx.SqlConn }

func NewSQLMessageStore(conn sqlx.SqlConn) (*SQLMessageStore, error) {
	if conn == nil {
		return nil, errors.New("message store connection is required")
	}
	return &SQLMessageStore{conn: conn}, nil
}

func (s *SQLMessageStore) Ping(ctx context.Context) error {
	var one int
	return s.conn.QueryRowCtx(ctx, &one, "SELECT 1")
}

func (s *SQLMessageStore) InsertIdempotent(ctx context.Context, message event.MessagePayload) (bool, error) {
	clientID := sql.NullString{String: message.ClientMessageID, Valid: message.ClientMessageID != ""}
	replyID := sql.NullInt64{Int64: message.ReplyMessageID, Valid: message.ReplyMessageID > 0}
	receiverID := sql.NullInt64{Int64: message.ReceiverID, Valid: message.SessionType == 0 && message.ReceiverID > 0}
	err := txctx.WithTransaction(ctx, s.conn, func(ctx context.Context) error {
		tx := txctx.GetSession(ctx)
		// Hold a per-session lock until commit so a later sequence cannot
		// become visible while an earlier insert in this session is pending.
		if err := lockSessionWrites(ctx, tx, message.SessionID); err != nil {
			return err
		}
		_, err := tx.ExecCtx(ctx, `
INSERT INTO message
    (message_id, sender_id, receiver_id, session_id, client_message_id, type, content, reply_id, session_type, created_time, updated_time)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`,
			message.MessageID, message.SenderID, receiverID, message.SessionID, clientID, message.MessageType,
			message.Content, replyID, message.SessionType, event.MessageTime(message.CreatedTime))
		if err != nil {
			return err
		}
		return chatdata.IndexMessage(ctx, tx, message)
	})
	if err == nil {
		return true, nil
	}
	var mysqlErr *mysql.MySQLError
	if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1062 {
		return false, fmt.Errorf("insert canonical message: %w", err)
	}
	stored, findErr := s.findIdentity(ctx, message.MessageID, message.SenderID, message.ClientMessageID)
	if findErr != nil {
		return false, fmt.Errorf("resolve duplicate canonical message: %w", findErr)
	}
	if !sameStoredMessage(stored, message) {
		return false, ErrMessageIdentityConflict
	}
	return false, nil
}

func lockSessionWrites(ctx context.Context, tx sqlx.Session, sessionID int64) error {
	_, err := tx.ExecCtx(ctx, `INSERT INTO message_session_write_lock (session_id) VALUES (?) ON DUPLICATE KEY UPDATE session_id=session_id`, sessionID)
	return err
}

func (s *SQLMessageStore) findIdentity(ctx context.Context, messageID, senderID int64, clientID string) (StoredMessage, error) {
	var stored StoredMessage
	if clientID == "" {
		return stored, s.conn.QueryRowCtx(ctx, &stored, `
SELECT message_id,sender_id,receiver_id,session_id,client_message_id,type,content,reply_id,session_type,created_time
FROM message WHERE message_id=? LIMIT 1`, messageID)
	}
	return stored, s.conn.QueryRowCtx(ctx, &stored, `
SELECT message_id,sender_id,receiver_id,session_id,client_message_id,type,content,reply_id,session_type,created_time
FROM message WHERE message_id=? OR (sender_id=? AND client_message_id=?)
ORDER BY message_id=? DESC LIMIT 1`, messageID, senderID, clientID, messageID)
}

func sameStoredMessage(stored StoredMessage, message event.MessagePayload) bool {
	expectedReceiver := sql.NullInt64{Int64: message.ReceiverID, Valid: message.SessionType == 0 && message.ReceiverID > 0}
	// Old events contain sub-millisecond timestamps. Existing rows may have
	// been rounded (MySQL default) or truncated (TIME_TRUNCATE_FRACTIONAL).
	// Only these two known lossy projections are valid; all identity/content
	// fields still have to match exactly. Millisecond events have one result.
	sameTime := stored.CreatedTime.Equal(event.MessageTime(message.CreatedTime)) ||
		stored.CreatedTime.Equal(message.CreatedTime.UTC().Truncate(time.Millisecond))
	return stored.MessageID == message.MessageID && stored.SenderID == message.SenderID && stored.ReceiverID == expectedReceiver && stored.SessionID == message.SessionID && stored.ClientMessageID.String == message.ClientMessageID && stored.MessageType == message.MessageType && stored.Content == message.Content && stored.ReplyMessageID.Int64 == message.ReplyMessageID && stored.SessionType == message.SessionType && sameTime
}
