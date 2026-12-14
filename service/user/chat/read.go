package chat

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type announcement struct {
	Text       string    `db:"announcement" json:"text"`
	Author     int64     `db:"author_id" json:"authorId,string"`
	AuthorName string    `db:"author_name" json:"authorName"`
	Revision   uint32    `db:"board_revision" json:"revision"`
	Updated    time.Time `db:"board_time" json:"updated"`
}

func board(ctx context.Context, conn sqlx.Session, sid int64) (announcement, error) {
	var a announcement
	err := conn.QueryRowCtx(ctx, &a, `SELECT c.announcement,c.author_id,COALESCE(u.nickname,'') AS author_name,c.board_revision,c.board_time
 FROM chat_state c LEFT JOIN user u ON u.user_id=c.author_id WHERE c.session_id=? AND c.board_revision>0`, sid)
	if missing(err) {
		return a, nil
	}
	return a, err
}

type patch struct {
	Message int64  `db:"message_id" json:"messageId,string"`
	Seq     int64  `db:"change_seq" json:"seq,string"`
	Kind    int32  `db:"message_type" json:"type"`
	Content string `db:"content" json:"content"`
}

type hint struct {
	Message int64 `db:"message_id" json:"messageId,string"`
	Count   int   `db:"comment_count" json:"comments"`
	Saved   bool  `db:"saved" json:"saved"`
}

// Limit each count to this parent's replies. A session-first plan rescans
// the entire conversation for every visible message. Comments cannot nest.
const commentCount = `IF(m.type=5,0,(SELECT COUNT(*) FROM message c FORCE INDEX (idx_message_reply)
 LEFT JOIN chat_revision v ON c.message_id=v.message_id
 WHERE c.reply_id=m.message_id AND c.session_id=m.session_id AND c.type=5 AND COALESCE(v.recalled,0)=0)) AS comment_count`

// idsArg is shared by the visible timeline and inbox. A duplicate is not
// silently counted twice or expanded into an unbounded IN clause.
func idsArg(raw string) ([]any, string, error) {
	const maxIDs = 200
	if raw == "" {
		return nil, "", nil
	}
	if len(raw) > maxIDs*20 || strings.Count(raw, ",") >= maxIDs {
		return nil, "", chatmsg.ErrInvalid
	}
	parts := strings.Split(raw, ",")
	ids := make([]any, 0, len(parts))
	seen := make(map[int64]bool, len(parts))
	for _, part := range parts {
		id, err := number(part, false)
		if err != nil || seen[id] {
			return nil, "", chatmsg.ErrInvalid
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, "(" + strings.Repeat("?,", len(ids)-1) + "?)", nil
}

func (h *Handler) state(r *http.Request, owner int64) (any, error) {
	ctx, q := r.Context(), r.URL.Query()
	sid, err := number(q.Get("sessionId"), false)
	if err != nil {
		return nil, err
	}
	after, err := number(q.Get("after"), true)
	if err != nil {
		return nil, err
	}
	revision, err := number(q.Get("board"), true)
	if err != nil {
		return nil, err
	}
	ids, clause, err := idsArg(q.Get("ids"))
	if err != nil {
		return nil, err
	}
	var head struct {
		Role  int64 `db:"role"`
		Seq   int64 `db:"seq"`
		Board int64 `db:"board"`
	}
	// This is the only query for an idle foreground poll.
	err = h.db.QueryRowCtx(ctx, &head, `SELECT u.role,COALESCE(c.change_seq,0) AS seq, COALESCE(c.board_revision,0) AS board
      FROM user_session u JOIN session s ON s.session_id=u.session_id
      LEFT JOIN chat_state c ON c.session_id=s.session_id WHERE u.user_id=? AND u.session_id=?
      AND u.status=0 AND s.status=0 AND s.type IN (0,1)`, owner, sid)
	if missing(err) {
		return nil, errDenied
	}
	if err != nil {
		return nil, err
	}
	var announcementData *announcement
	if head.Board > revision {
		current, err := board(ctx, h.db, sid)
		if err != nil {
			return nil, err
		}
		announcementData = &current
	}
	patches := []patch{}
	if head.Seq > after {
		if err = h.db.QueryRowsCtx(ctx, &patches, `SELECT message_id,change_seq,message_type,content FROM chat_revision
          WHERE session_id=? AND change_seq>? ORDER BY change_seq LIMIT 51`, sid, after); err != nil {
			return nil, err
		}
	}
	more := len(patches) > 50
	if more {
		patches = patches[:50]
	}
	hints := []hint{}
	if len(ids) != 0 {
		args := append([]any{owner, sid}, ids...)
		if err = h.db.QueryRowsCtx(ctx, &hints, `SELECT m.message_id,(f.id IS NOT NULL) AS saved,`+commentCount+`
          FROM message m LEFT JOIN chat_favorite f ON f.message_id=m.message_id AND f.user_id=? AND f.active_link=1
          WHERE m.session_id=? AND m.message_id IN `+clause, args...); err != nil {
			return nil, err
		}
	}
	return map[string]any{"role": head.Role, "announcement": announcementData, "changes": patches, "hasMore": more, "hints": hints}, nil
}

type row struct {
	Cursor  int64     `db:"cursor_value" json:"cursor,string"`
	Session int64     `db:"session_id" json:"sessionId,string"`
	Message int64     `db:"message_id" json:"messageId,string"`
	Reply   int64     `db:"reply_id" json:"replyId,string,omitempty"`
	Sender  int64     `db:"sender_id" json:"senderId,string"`
	Author  string    `db:"author" json:"author"`
	Kind    int32     `db:"message_type" json:"type"`
	Content string    `db:"content" json:"content"`
	Time    time.Time `db:"created_time" json:"createdTime"`
	Saved   bool      `db:"saved" json:"saved"`
	Count   int       `db:"comment_count" json:"comments"`
}

const selection = `m.session_id,m.message_id,COALESCE(m.reply_id,0) AS reply_id,m.sender_id,COALESCE(a.nickname,'') AS author,
 COALESCE(v.message_type,m.type) AS message_type,COALESCE(v.content,m.content) AS content,m.created_time,
 EXISTS(SELECT 1 FROM chat_favorite f WHERE f.message_id=m.message_id AND f.user_id=u.user_id AND f.active_link=1) AS saved,` + commentCount
const joins = ` JOIN user_session u ON u.session_id=m.session_id AND u.user_id=? AND u.status=0
 JOIN session s ON s.session_id=m.session_id AND s.status=0 LEFT JOIN user a ON a.user_id=m.sender_id
 LEFT JOIN chat_revision v ON v.message_id=m.message_id `

const unreadMention = ` AND (u.last_read_message_created_time IS NULL OR m.created_time>u.last_read_message_created_time OR
   (m.created_time=u.last_read_message_created_time AND m.message_id>u.last_read_message_id))`

// badges returns identifiers for reminders and revisions of the listed
// previews, without reading every conversation's full offline/read counts.
func (h *Handler) badges(ctx context.Context, owner int64, raw string) (any, error) {
	ids, clause, err := idsArg(raw)
	if err != nil {
		return nil, err
	}
	type reminder struct {
		Session int64 `db:"session_id" json:"sessionId,string"`
		Message int64 `db:"message_id" json:"messageId,string"`
	}
	notices := []reminder{}
	err = h.db.QueryRowsCtx(ctx, &notices, `SELECT m.session_id,m.message_id FROM chat_mention b
      JOIN message m ON m.message_id=b.message_id
      JOIN user_session u ON u.user_id=b.user_id AND u.session_id=m.session_id AND u.status=0
      JOIN session s ON s.session_id=m.session_id AND s.status=0
      WHERE b.user_id=? AND b.active_link=1`+unreadMention+` ORDER BY b.id DESC LIMIT 200`, owner)
	if err != nil {
		return nil, err
	}
	changes := []patch{}
	if len(ids) != 0 {
		args := append([]any{owner}, ids...)
		err = h.db.QueryRowsCtx(ctx, &changes, `SELECT r.message_id,r.change_seq,r.message_type,r.content FROM chat_revision r
         JOIN user_session u ON u.user_id=? AND u.session_id=r.session_id AND u.status=0
         JOIN session s ON s.session_id=u.session_id AND s.status=0
         WHERE r.message_id IN `+clause, args...)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"items": notices, "changes": changes}, nil
}

func (h *Handler) library(r *http.Request, owner int64) (any, error) {
	q := r.URL.Query()
	before, err := number(q.Get("before"), true)
	if err != nil {
		return nil, err
	}
	table, extra := "chat_favorite", ""
	switch q.Get("kind") {
	case "favorites":
	case "mentions":
		table = "chat_mention"
		extra = unreadMention
	case "badges":
		return h.badges(r.Context(), owner, q.Get("ids"))
	default:
		return nil, chatmsg.ErrInvalid
	}
	args := []any{owner, owner}
	if before > 0 {
		extra += " AND b.id<?"
		args = append(args, before)
	}
	items := []row{}
	err = h.db.QueryRowsCtx(r.Context(), &items, "SELECT b.id AS cursor_value,"+selection+" FROM "+table+" b JOIN message m ON m.message_id=b.message_id"+joins+
		"WHERE b.user_id=? AND b.active_link=1 AND COALESCE(v.recalled,0)=0"+extra+" ORDER BY b.id DESC LIMIT 51", args...)
	if err != nil {
		return nil, err
	}
	more := len(items) > 50
	if more {
		items = items[:50]
	}
	return map[string]any{"items": items, "hasMore": more}, nil
}

const rowQuery = "SELECT 0 AS cursor_value," + selection + " FROM message m" + joins + "WHERE m.session_id=?"

func (h *Handler) thread(r *http.Request, owner int64) (any, error) {
	ctx, q := r.Context(), r.URL.Query()
	sid, err := number(q.Get("sessionId"), false)
	if err != nil {
		return nil, err
	}
	id, err := number(q.Get("messageId"), false)
	if err != nil {
		return nil, err
	}
	var root row
	if err = h.db.QueryRowCtx(ctx, &root, rowQuery+" AND m.message_id=?", owner, sid, id); err != nil {
		return nil, err
	}
	items := []row{}
	if q.Get("kind") == "context" {
		// A favorite or quote can predate the local 200-row render window.
		// Return neighbors directly, with no Offline ACK or ReadAck side effects.
		if err = h.db.QueryRowsCtx(ctx, &items, rowQuery+` AND (m.created_time<? OR (m.created_time=? AND m.message_id<?))
     ORDER BY m.created_time DESC,m.message_id DESC LIMIT 20`, owner, sid, root.Time, root.Time, id); err != nil {
			return nil, err
		}
		tail := []row{}
		if err = h.db.QueryRowsCtx(ctx, &tail, rowQuery+` AND (m.created_time>? OR (m.created_time=? AND m.message_id>?))
     ORDER BY m.created_time,m.message_id LIMIT 20`, owner, sid, root.Time, root.Time, id); err != nil {
			return nil, err
		}
		items = append(append(items, root), tail...)
		return map[string]any{"root": root, "items": items}, nil
	}
	before, err := number(q.Get("before"), true)
	if err != nil || root.Kind == chatmsg.Comment || q.Get("kind") != "" {
		return nil, chatmsg.ErrInvalid
	}
	args := []any{owner, sid, id, chatmsg.Comment}
	predicate := " AND m.reply_id=? AND m.type=?"
	if before > 0 {
		predicate += ` AND (m.created_time,m.message_id)<(SELECT p.created_time,p.message_id FROM message p
  WHERE p.session_id=? AND p.reply_id=? AND p.message_id=?)`
		args = append(args, sid, id, before)
	}
	err = h.db.QueryRowsCtx(ctx, &items, rowQuery+predicate+" ORDER BY m.created_time DESC,m.message_id DESC LIMIT 51", args...)
	if err != nil {
		return nil, err
	}
	more := len(items) > 50
	if more {
		items = items[:50]
	}
	return map[string]any{"root": root, "items": items, "hasMore": more}, nil
}
