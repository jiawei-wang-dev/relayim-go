// Package chatdata validates, indexes and projects chat records in the calling transaction.
package chatdata

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// ValidatePublish runs at the signed user-RPC boundary, never on Realtime.
// An attachment cannot be re-bound to a different owner, session or send.
func ValidatePublish(ctx context.Context, tx sqlx.Session, p event.MessagePayload) error {
	d, err := chatmsg.DecodeClient(p.MessageType, p.Content, p.SessionType == 1, p.SenderID, p.ReplyMessageID)
	if err != nil {
		return err
	}
	if p.MessageType == chatmsg.Comment {
		var valid int
		err = tx.QueryRowCtx(ctx, &valid, `SELECT COUNT(*) FROM message m LEFT JOIN chat_revision r ON r.message_id=m.message_id
    WHERE m.message_id=? AND m.session_id=? AND m.type<>? AND COALESCE(r.recalled,0)=0`, p.ReplyMessageID, p.SessionID, chatmsg.Comment)
		if err != nil {
			return err
		}
		if valid != 1 {
			return chatmsg.ErrInvalid
		}
	}
	if d.File != nil {
		if !chatmsg.ValidClientID(p.ClientMessageID) {
			return chatmsg.ErrInvalid
		}
		var stored chatmsg.File
		err = tx.QueryRowCtx(ctx, &stored, `SELECT file_id,file_name,byte_size,media_type,digest FROM chat_attachment
   WHERE file_id=? AND sender_id=? AND session_id=? AND client_message_id=? AND ready_at IS NOT NULL AND message_id IS NULL`, d.File.ID, p.SenderID, p.SessionID, p.ClientMessageID)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, sqlx.ErrNotFound) {
			return chatmsg.ErrInvalid
		}
		if err != nil {
			return err
		}
		if stored != *d.File {
			return chatmsg.ErrInvalid
		}
	}
	return CheckMembers(ctx, tx, p.SessionID, d.Mentions)
}

// CheckMembers validates all recipients against the current conversation in one lookup.
func CheckMembers(ctx context.Context, tx sqlx.Session, session int64, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, 1, 1+len(ids))
	args[0] = session
	for _, id := range ids {
		args = append(args, id)
	}
	var count int
	err := tx.QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM user_session WHERE session_id=? AND status=0 AND user_id IN (`+strings.Repeat("?,", len(ids)-1)+"?)", args...)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return chatmsg.ErrInvalid
	}
	return nil
}

// IndexMessage materializes the attachment link or mention rows in the same
// transaction as the message. Malformed Kafka input must reach the DLQ.
func IndexMessage(ctx context.Context, tx sqlx.Session, p event.MessagePayload) error {
	if p.MessageType != chatmsg.Rich && p.MessageType != chatmsg.Comment {
		return nil
	}
	d, err := chatmsg.DecodeClient(p.MessageType, p.Content, p.SessionType == 1, p.SenderID, p.ReplyMessageID)
	if err != nil {
		return err
	}
	if d.File == nil {
		return IndexMentions(ctx, tx, p.MessageID, d.Mentions)
	}
	f := d.File
	res, err := tx.ExecCtx(ctx, `UPDATE chat_attachment SET message_id=?
        WHERE file_id=? AND sender_id=? AND session_id=? AND client_message_id=?
        AND message_id IS NULL AND ready_at IS NOT NULL AND digest=? AND byte_size=? AND media_type=? AND BINARY file_name=BINARY ?`,
		p.MessageID, f.ID, p.SenderID, p.SessionID, p.ClientMessageID, f.SHA256, f.Size, f.MIME, f.Name)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return chatmsg.ErrInvalid
	}
	return nil
}

// IndexMentions uses one bounded write for initial publication and for edits.
// ReadAck remains the only signal which clears a user's unread mention.
func IndexMentions(ctx context.Context, tx sqlx.Session, id int64, mentions []string) error {
	if len(mentions) == 0 {
		return nil
	}
	args := make([]any, 0, 2*len(mentions))
	for _, user := range mentions {
		args = append(args, id, user)
	}
	_, err := tx.ExecCtx(ctx, `INSERT INTO chat_mention(message_id,user_id) VALUES `+strings.Repeat("(?,?),", len(mentions)-1)+"(?,?)", args...)
	return err
}
