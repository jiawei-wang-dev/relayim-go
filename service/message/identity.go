package message

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/service/chatdata"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var ErrInvalidReplyTarget = errors.New("reply target does not belong to conversation")

// ReserveIdentity records the canonical event before its first publish. A
// reservation survives Redis loss but only a stored message proves acceptance.
func (s *SQLMessageStore) ReserveIdentity(ctx context.Context, proposed event.MessageEvent, payload []byte) ([]byte, bool, error) {
	var canonical []byte
	var stored bool
	err := txctx.WithTransaction(ctx, s.conn, func(ctx context.Context) error {
		tx := txctx.GetSession(ctx)
		p := proposed.Payload
		if p.ReplyMessageID > 0 {
			var target int64
			err := tx.QueryRowCtx(ctx, &target, `SELECT message_id FROM message WHERE message_id=? AND session_id=? AND session_type=?`, p.ReplyMessageID, p.SessionID, p.SessionType)
			if errors.Is(err, sqlx.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
				return ErrInvalidReplyTarget
			}
			if err != nil {
				return err
			}
		}
		// Reservation row locking also serializes cleanup with a concurrent
		// retry. The message lookup below is a current read after that lock.
		if _, err := tx.ExecCtx(ctx, `INSERT INTO message_publish_identity (sender_id,client_message_id,event_payload)
VALUES (?,?,?) ON DUPLICATE KEY UPDATE event_payload=event_payload`, p.SenderID, p.ClientMessageID, payload); err != nil {
			return err
		}
		var reserved struct {
			Payload []byte `db:"event_payload"`
		}
		if err := tx.QueryRowCtx(ctx, &reserved, `SELECT event_payload FROM message_publish_identity WHERE sender_id=? AND client_message_id=? FOR UPDATE`, p.SenderID, p.ClientMessageID); err != nil {
			return err
		}
		var existing StoredMessage
		err := tx.QueryRowCtx(ctx, &existing, `SELECT message_id,sender_id,receiver_id,session_id,client_message_id,type,content,reply_id,session_type,created_time
FROM message WHERE sender_id=? AND client_message_id=? FOR UPDATE`, p.SenderID, p.ClientMessageID)
		if err == nil {
			// Rows written before durable reservations can still recover their ID.
			if existing.ClientMessageID.String != p.ClientMessageID || existing.SessionID != p.SessionID ||
				existing.SessionType != p.SessionType || existing.ReceiverID.Int64 != p.ReceiverID ||
				existing.MessageType != p.MessageType || existing.Content != p.Content || existing.ReplyMessageID.Int64 != p.ReplyMessageID {
				return ErrMessageIdentityConflict
			}
			p.MessageID = existing.MessageID
			p.CreatedTime = existing.CreatedTime.UTC()
			proposed.Payload = p
			canonical, err = event.EncodeMessage(proposed)
			if err != nil {
				return err
			}
			if _, err = tx.ExecCtx(ctx, `DELETE FROM message_publish_identity WHERE sender_id=? AND client_message_id=?`, p.SenderID, p.ClientMessageID); err != nil {
				return err
			}
			stored = err == nil
			return err
		}
		if !errors.Is(err, sqlx.ErrNotFound) && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		// Existing identities must remain retryable even if a mention recipient has left
		// or the parent has since been recalled. Only validate a new reservation.
		if (p.MessageType == chatmsg.Rich || p.MessageType == chatmsg.Comment) && bytes.Equal(reserved.Payload, payload) {
			if err := chatdata.ValidatePublish(ctx, tx, p); err != nil {
				return err
			}
		}
		canonical = reserved.Payload
		return nil
	})
	return canonical, stored, err
}

type IdentityStats struct {
	Rows, Bytes   int64
	OldestSeconds float64
}

// PruneStoredIdentities removes only reservations backed by a committed
// message. Pending reservations retain their canonical ID across retries.
func (s *SQLMessageStore) PruneStoredIdentities(ctx context.Context, limit int) (int64, error) {
	if limit < 1 || limit > 1000 {
		return 0, errors.New("invalid cleanup batch size")
	}
	var rows []struct {
		SenderID int64  `db:"sender_id"`
		ClientID string `db:"client_message_id"`
	}
	err := s.conn.QueryRowsCtx(ctx, &rows, `SELECT p.sender_id,p.client_message_id
FROM message_publish_identity p JOIN message m ON m.sender_id=p.sender_id AND m.client_message_id=p.client_message_id
ORDER BY p.created_time LIMIT ?`, limit)
	if err != nil {
		return 0, err
	}
	var count int64
	for _, row := range rows {
		result, err := s.conn.ExecCtx(ctx, `DELETE FROM message_publish_identity WHERE sender_id=? AND client_message_id=?
AND EXISTS (SELECT 1 FROM message WHERE sender_id=? AND client_message_id=?)`, row.SenderID, row.ClientID, row.SenderID, row.ClientID)
		if err != nil {
			return count, fmt.Errorf("clean stored message identity: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return count, err
		}
		count += n
	}
	return count, nil
}

func (s *SQLMessageStore) IdentityStats(ctx context.Context) (IdentityStats, error) {
	var row struct {
		Rows   int64        `db:"row_count"`
		Bytes  int64        `db:"payload_bytes"`
		Oldest sql.NullTime `db:"oldest"`
	}
	err := s.conn.QueryRowCtx(ctx, &row, `SELECT COUNT(*) AS row_count,COALESCE(SUM(OCTET_LENGTH(event_payload)),0) AS payload_bytes,MIN(created_time) AS oldest FROM message_publish_identity`)
	stats := IdentityStats{Rows: row.Rows, Bytes: row.Bytes}
	if row.Oldest.Valid {
		stats.OldestSeconds = time.Since(row.Oldest.Time).Seconds()
	}
	return stats, err
}
