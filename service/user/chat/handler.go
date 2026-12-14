// Package chat serves authenticated attachments, message changes and conversation views.
package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	errDenied   = errors.New("chat access denied")
	errConflict = errors.New("changed since last view")
	errLimit    = errors.New("file size exceeded")
	errBusy     = errors.New("transfers busy")
)

// Objects is the authenticated application’s private object storage boundary.
type Objects interface {
	PutChat(context.Context, string, string, []byte) error
	ReadChat(context.Context, string, string) (io.ReadCloser, error)
}

// Handler serves conversation resources only after internal identity verification.
type Handler struct {
	logger  *logsafe.Logger
	db      sqlx.SqlConn
	objects Objects
	bucket  string
	slots   chan struct{}
}

// New shares the process database, storage client and redacting logger.
func New(db sqlx.SqlConn, objects Objects, bucket string, logger *logsafe.Logger) (http.Handler, error) {
	if db == nil || objects == nil || bucket == "" || logger == nil {
		return nil, errors.New("chat dependencies required")
	}
	// Limit simultaneous in-memory transfers to four per user API process.
	return &Handler{db: db, objects: objects, bucket: bucket, slots: make(chan struct{}, 4), logger: logger}, nil
}

var _ http.Handler = (*Handler)(nil)

type action string

const (
	edit   action = "edit"
	recall action = "recall"
)

type command struct {
	Session  wireid.ID `json:"sessionId"`
	Message  wireid.ID `json:"messageId"`
	Action   action    `json:"action"`
	Revision uint32    `json:"revision"`
	Text     *string   `json:"text"`
	Mentions []string  `json:"mentions"`
	Saved    *bool     `json:"saved"`
}

// valid distinguishes a deliberate clear from a missing or null value.
func (c command) valid(path string) bool {
	if c.Session <= 0 {
		return false
	}
	switch path {
	case "announcement":
		return c.Text != nil && c.Message == 0 && c.Action == "" && c.Saved == nil && len(c.Mentions) == 0
	case "favorite":
		return c.Message > 0 && c.Saved != nil && c.Text == nil && c.Action == "" && len(c.Mentions) == 0
	case "revise":
		return c.Message > 0 && c.Saved == nil && ((c.Action == edit && c.Text != nil) ||
			(c.Action == recall && (c.Text == nil || *c.Text == "") && len(c.Mentions) == 0))
	default:
		return false
	}
}

// ServeHTTP validates ownership and command shapes before any data access.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	id, err := auth.GetIdentity(r.Context())
	if err != nil || id.UserID <= 0 {
		h.failure(w, r, errDenied)
		return
	}
	owner := id.UserID
	var value any
	path := strings.TrimPrefix(r.URL.Path, "/api/user/chat/")
	switch r.Method + " " + path {
	case "POST upload":
		value, err = h.upload(w, r, owner)
	case "GET file":
		err = h.download(w, r, owner)
		if err == nil {
			return
		}
	case "GET library":
		value, err = h.library(r, owner)
	case "GET state":
		value, err = h.state(r, owner)
	case "GET thread":
		value, err = h.thread(r, owner)
	case "POST favorite", "POST revise", "POST announcement":
		var body command
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, chatmsg.MaxCommand))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || !body.valid(path) {
			h.failure(w, r, chatmsg.ErrInvalid)
			return
		}
		value, err = h.mutate(r.Context(), owner, path, body)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.failure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(appcommon.Success(value)); err != nil {
		h.logFailure(r, err, http.StatusBadGateway)
	}
}

// Keep arbitrary URL paths, query strings and message bodies out of logs.
func operation(path string) string {
	switch name := strings.TrimPrefix(path, "/api/user/chat/"); name {
	case "upload", "file", "library", "state", "thread", "favorite", "revise", "announcement":
		return name
	default:
		return "unknown"
	}
}

func (h *Handler) logFailure(r *http.Request, err error, status int) {
	report := h.logger.Warn
	if status >= 500 && !errors.Is(err, context.Canceled) {
		report = h.logger.Error
	}
	report(r.Context(), "chat request failed",
		logsafe.Field{Key: "request_id", Value: r.Header.Get(chatmsg.RequestHeader)},
		logsafe.Field{Key: "operation", Value: operation(r.URL.Path)},
		logsafe.Field{Key: "status", Value: status},
		logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
}

func (h *Handler) failure(w http.ResponseWriter, r *http.Request, err error) {
	status, message := 503, "服务暂时不可用，请稍后重试"
	switch {
	case errors.Is(err, chatmsg.ErrInvalid):
		status, message = 400, "消息或附件信息无效"
	case errors.Is(err, errDenied):
		status, message = 403, "没有操作权限，或已不在此会话中"
	case missing(err):
		status, message = 404, "消息暂不可用，请稍后重试"
	case errors.Is(err, errConflict):
		status, message = 409, "内容已更新，请检查最新版本后重试"
	case errors.Is(err, errLimit):
		status, message = 413, "文件须大于 0 字节且不超过 10 MB"
	case errors.Is(err, errBusy):
		status, message = 429, "同时传输的文件较多，请稍后重试"
	}
	w.Header().Set("Content-Type", "application/json")
	h.logFailure(r, err, status)
	w.WriteHeader(status)
	if writeErr := json.NewEncoder(w).Encode(map[string]any{"code": status * 100, "message": message}); writeErr != nil {
		h.logFailure(r, writeErr, http.StatusBadGateway)
	}
}

func missing(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, sqlx.ErrNotFound)
}

func number(raw string, optional bool) (int64, error) {
	if raw == "" && optional {
		return 0, nil
	}
	if raw == "" || raw[0] < '1' || raw[0] > '9' {
		return 0, chatmsg.ErrInvalid
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, chatmsg.ErrInvalid
	}
	return v, nil
}

type membership struct {
	Kind int64 `db:"kind"`
	Role int64 `db:"role"`
}

func member(ctx context.Context, conn sqlx.Session, user, session int64, lock bool) (membership, error) {
	var m membership
	query := `SELECT s.type AS kind,u.role FROM user_session u JOIN session s ON s.session_id=u.session_id
 WHERE u.user_id=? AND u.session_id=? AND u.status=0 AND s.status=0 AND s.type IN (0,1)`
	if lock {
		query += " FOR SHARE"
	}
	err := conn.QueryRowCtx(ctx, &m, query, user, session)
	if missing(err) {
		return m, errDenied
	}
	return m, err
}
