package chat

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/service/chatdata"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type target struct {
	Sender   int64  `db:"sender_id"`
	Kind     int32  `db:"type"`
	Content  string `db:"content"`
	Revision uint32 `db:"revision"`
	Recalled bool   `db:"recalled"`
}

func (h *Handler) mutate(ctx context.Context, owner int64, path string, body command) (any, error) {
	sid, mid := int64(body.Session), int64(body.Message)
	var response any
	err := txctx.WithTransaction(ctx, h.db, func(ctx context.Context) error {
		tx := txctx.GetSession(ctx)
		m, err := member(ctx, tx, owner, sid, true)
		if err != nil {
			return err
		}
		if path == "announcement" {
			if m.Kind != social.SessionGroup || m.Role > social.RoleAdmin {
				return errDenied
			}
			response, err = publishBoard(ctx, tx, owner, body)
			return err
		}
		var t target
		err = tx.QueryRowCtx(ctx, &t, `SELECT m.sender_id,m.type,m.content,COALESCE(r.revision,0) AS revision,COALESCE(r.recalled,0) AS recalled
     FROM message m LEFT JOIN chat_revision r ON r.message_id=m.message_id WHERE m.session_id=? AND m.message_id=? FOR UPDATE`, sid, mid)
		if err != nil {
			return err
		}
		if path == "favorite" {
			if *body.Saved && t.Recalled {
				return errConflict
			}
			response = map[string]bool{"saved": *body.Saved}
			return setFavorite(ctx, tx, owner, body)
		}
		if t.Sender != owner {
			return errDenied
		}
		if t.Recalled || t.Revision != body.Revision {
			return errConflict
		}
		if t.Kind != chatmsg.Text && t.Kind != chatmsg.Rich && t.Kind != chatmsg.Comment {
			return chatmsg.ErrInvalid
		}
		if body.Action == edit && m.Kind == social.SessionSingle {
			if err = canSendDirect(ctx, tx, owner, sid); err != nil {
				return err
			}
		}
		response, err = revise(ctx, tx, owner, m, t, body)
		return err
	})
	return response, err
}

func publishBoard(ctx context.Context, tx sqlx.Session, owner int64, body command) (announcement, error) {
	text := strings.TrimSpace(*body.Text)
	if utf8.RuneCountInString(text) > 600 {
		return announcement{}, chatmsg.ErrInvalid
	}
	sid := int64(body.Session)
	if _, err := tx.ExecCtx(ctx, `INSERT INTO chat_state(session_id) VALUES(?) ON DUPLICATE KEY UPDATE session_id=session_id`, sid); err != nil {
		return announcement{}, err
	}
	result, err := tx.ExecCtx(ctx, `UPDATE chat_state SET announcement=?,author_id=?,board_revision=board_revision+1,board_time=UTC_TIMESTAMP(3)
 WHERE session_id=? AND board_revision=?`, text, owner, sid, body.Revision)
	if err != nil {
		return announcement{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return announcement{}, err
	}
	if n != 1 {
		return announcement{}, errConflict
	}
	return board(ctx, tx, sid)
}

func setFavorite(ctx context.Context, tx sqlx.Session, owner int64, body command) error {
	mid := int64(body.Message)
	if *body.Saved {
		_, err := tx.ExecCtx(ctx, `INSERT INTO chat_favorite(user_id,message_id) VALUES(?,?) ON DUPLICATE KEY UPDATE message_id=message_id`, owner, mid)
		return err
	}
	_, err := tx.ExecCtx(ctx, `UPDATE chat_favorite SET deleted_at=UTC_TIMESTAMP(3) WHERE user_id=? AND message_id=? AND active_link=1`, owner, mid)
	return err
}

func canSendDirect(ctx context.Context, tx sqlx.Session, owner, sid int64) error {
	var peer int64
	err := tx.QueryRowCtx(ctx, &peer, `SELECT p.user_id FROM user_session p
 JOIN friend f ON f.user_id=? AND f.friend_id=p.user_id AND f.status=0
 JOIN friend b ON b.friend_id=f.user_id AND b.user_id=p.user_id AND b.status=0
 WHERE p.session_id=? AND p.status=0 AND p.user_id<>? LIMIT 1`, owner, sid, owner)
	if missing(err) {
		return errDenied
	}
	return err
}

func revise(ctx context.Context, tx sqlx.Session, owner int64, m membership, t target, body command) (patch, error) {
	var zero patch
	sid, mid := int64(body.Session), int64(body.Message)
	kind := int32(chatmsg.Rich)
	if t.Kind == chatmsg.Comment {
		kind = chatmsg.Comment
	}
	d := chatmsg.Detail{Revision: t.Revision + 1}
	switch body.Action {
	case edit:
		var old chatmsg.Detail
		if t.Kind != chatmsg.Text && (json.Unmarshal([]byte(t.Content), &old) != nil || old.File != nil) {
			return zero, chatmsg.ErrInvalid
		}
		d.Text = strings.TrimSpace(*body.Text)
		if d.Text == "" {
			return zero, chatmsg.ErrInvalid
		}
		d.Mentions = body.Mentions
		if err := chatmsg.ValidateMentions(d, m.Kind == social.SessionGroup, owner); err != nil {
			return zero, err
		}
		if err := chatdata.CheckMembers(ctx, tx, sid, d.Mentions); err != nil {
			return zero, err
		}
	case recall:
		d.Recalled = true
	default:
		return zero, chatmsg.ErrInvalid
	}
	content, err := chatmsg.Encode(d)
	if err != nil {
		return zero, err
	}
	// This session row is held until commit. Concurrent edits cannot commit
	// out of cursor order, including two writes in the same millisecond.
	if _, err = tx.ExecCtx(ctx, `INSERT INTO chat_state(session_id,change_seq) VALUES(?,1)
  ON DUPLICATE KEY UPDATE change_seq=change_seq+1`, sid); err != nil {
		return zero, err
	}
	var seq int64
	if err = tx.QueryRowCtx(ctx, &seq, "SELECT change_seq FROM chat_state WHERE session_id=?", sid); err != nil {
		return zero, err
	}
	if _, err = tx.ExecCtx(ctx, `INSERT INTO chat_revision(message_id,session_id,change_seq,revision,recalled,message_type,content)
 VALUES(?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE change_seq=VALUES(change_seq),revision=VALUES(revision),recalled=VALUES(recalled),
 message_type=VALUES(message_type),content=VALUES(content)`, mid, sid, seq, d.Revision, d.Recalled, kind, content); err != nil {
		return zero, err
	}
	if _, err = tx.ExecCtx(ctx, "UPDATE chat_mention SET deleted_at=UTC_TIMESTAMP(3) WHERE message_id=? AND active_link=1", mid); err != nil {
		return zero, err
	}
	if err = chatdata.IndexMentions(ctx, tx, mid, d.Mentions); err != nil {
		return zero, err
	}
	if d.Recalled {
		if _, err = tx.ExecCtx(ctx, "UPDATE chat_favorite SET deleted_at=UTC_TIMESTAMP(3) WHERE message_id=? AND active_link=1", mid); err != nil {
			return zero, err
		}
	}
	return patch{Message: mid, Seq: seq, Kind: kind, Content: content}, nil
}
