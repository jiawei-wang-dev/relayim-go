package offline

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type MessageView struct {
	MessageID       int64      `json:"messageId"`
	ClientMessageID string     `json:"clientMessageId,omitempty"`
	SessionID       int64      `json:"sessionId"`
	SenderID        int64      `json:"senderId"`
	Type            int64      `json:"type"`
	Content         string     `json:"content"`
	ReplyID         int64      `json:"replyId,omitempty"`
	SessionType     int64      `json:"sessionType"`
	CreatedTime     time.Time  `json:"createdTime"`
	Delivered       *bool      `json:"delivered,omitempty"`
	DeliveredAt     *time.Time `json:"deliveredAt,omitempty"`
	Read            *bool      `json:"read,omitempty"`
}

type NotificationView struct {
	ID          int64           `json:"notificationId"`
	MessageID   string          `json:"messageId"`
	Type        int64           `json:"type"`
	Content     json.RawMessage `json:"content"`
	CreatedTime time.Time       `json:"createdTime"`
}

type Handler struct {
	service *Service
	signer  *auth.IdentitySigner
	ready   func() bool
}

func NewHandler(service *Service, signer *auth.IdentitySigner, ready func() bool) (http.Handler, error) {
	if service == nil || signer == nil || ready == nil {
		return nil, errors.New("offline HTTP dependencies are required")
	}
	h := &Handler{service: service, signer: signer, ready: ready}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, appcommon.Success(map[string]string{"status": "ok"}))
	})
	mux.HandleFunc("GET /readyz", h.readiness)
	mux.Handle("GET /api/offline/data", h.protected(http.HandlerFunc(h.summaries)))
	mux.Handle("GET /api/offline/sessions", h.protected(http.HandlerFunc(h.summaryPage)))
	mux.Handle("GET /api/offline/read-window", h.protected(http.HandlerFunc(h.readWindow)))
	mux.Handle("POST /api/offline/messages", h.protected(http.HandlerFunc(h.pull)))
	mux.Handle("POST /api/offline/messages/ack", h.protected(http.HandlerFunc(h.ack)))
	mux.Handle("POST /api/offline/historical/messages", h.protected(http.HandlerFunc(h.history)))
	mux.Handle("GET /api/offline/notification/{userId}/unread", h.protected(http.HandlerFunc(h.notifications)))
	mux.Handle("GET /api/offline/notification/{userId}/unread/count", h.protected(http.HandlerFunc(h.notificationCount)))
	mux.Handle("POST /api/offline/notification/{userId}/read/{notificationId}", h.protected(http.HandlerFunc(h.markOne)))
	mux.Handle("POST /api/offline/notification/{userId}/read/batch", h.protected(http.HandlerFunc(h.markBatch)))
	mux.Handle("POST /api/offline/notification/{userId}/read/all", h.protected(http.HandlerFunc(h.markAll)))
	return mux, nil
}
func (h *Handler) protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, err := h.signer.Verify(r)
		if err != nil {
			fail(w, appcommon.NewError(appcommon.NoAuthError))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), identity)))
	})
}
func (h *Handler) readiness(w http.ResponseWriter, _ *http.Request) {
	if !h.ready() {
		write(w, http.StatusServiceUnavailable, appcommon.Response[any]{Code: appcommon.DependencyError.Code, Message: "not ready"})
		return
	}
	write(w, http.StatusOK, appcommon.Success(map[string]string{"status": "ready"}))
}
func (h *Handler) summaries(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.GetIdentity(r.Context())
	value, err := h.service.Summaries(r.Context(), id.UserID)
	respondMessages(w, r, value, err)
}
func (h *Handler) summaryPage(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.GetIdentity(r.Context())
	after, limit := int64(0), 100
	var err error
	if raw := r.URL.Query().Get("afterSessionId"); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 || strconv.FormatInt(after, 10) != raw {
			fail(w, ErrInvalidCursor)
			return
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			fail(w, ErrInvalidCursor)
			return
		}
	}
	value, err := h.service.SummaryPage(r.Context(), id.UserID, after, limit)
	respondMessages(w, r, value, err)
}
func (h *Handler) pull(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.GetIdentity(r.Context())
	var body struct {
		SessionID          wireid.ID `json:"sessionId"`
		UnreadOfflineCount int32     `json:"unreadOfflineCount"`
		LastAckMessageID   wireid.ID `json:"lastAckMessageId"`
		Limit              int       `json:"limit"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Limit == 0 {
		body.Limit = 100
	}
	rows, ack, err := h.service.Pull(r.Context(), id.UserID, int64(body.SessionID), body.Limit)
	respondMessages(w, r, map[string]any{"messages": messageViews(rows), "lastAckMessageId": ack, "unreadOfflineCount": len(rows)}, err)
}

func (h *Handler) readWindow(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.GetIdentity(r.Context())
	sessionID, err := strconv.ParseInt(r.URL.Query().Get("sessionId"), 10, 64)
	if err != nil || sessionID <= 0 {
		fail(w, ErrInvalidCursor)
		return
	}
	limit := 40
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			fail(w, ErrInvalidCursor)
			return
		}
	}
	rows, position, err := h.service.ReadWindow(r.Context(), identity.UserID, sessionID, limit)
	value := map[string]any{"messages": historyMessageViews(rows), "lastReadMessageId": position.MessageID}
	if position.MessageID > 0 {
		value["lastReadMessageCreatedTime"] = position.CreatedTime
	}
	respondMessages(w, r, value, err)
}
func (h *Handler) ack(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.GetIdentity(r.Context())
	var body struct {
		SessionID        wireid.ID `json:"sessionId"`
		LastAckMessageID wireid.ID `json:"lastAckMessageId"`
	}
	if !decode(w, r, &body) {
		return
	}
	current, err := h.service.ACK(r.Context(), id.UserID, int64(body.SessionID), int64(body.LastAckMessageID))
	respondMessages(w, r, map[string]int64{"lastAckMessageId": current}, err)
}
func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.GetIdentity(r.Context())
	var body struct {
		SessionID         wireid.ID `json:"sessionId"`
		BeforeCreatedTime string    `json:"beforeCreatedTime"`
		BeforeMessageID   wireid.ID `json:"beforeMessageId"`
		Limit             int       `json:"limit"`
		Time              string    `json:"time"`
	}
	if !decode(w, r, &body) {
		return
	}
	raw := body.BeforeCreatedTime
	beforeMessageID := int64(body.BeforeMessageID)
	if raw == "" {
		raw = body.Time
		if raw != "" && beforeMessageID == 0 {
			beforeMessageID = math.MaxInt64
		}
	}
	before, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		fail(w, ErrInvalidCursor)
		return
	}
	if body.Limit == 0 {
		body.Limit = 50
	}
	rows, err := h.service.History(r.Context(), id.UserID, int64(body.SessionID), before, beforeMessageID, body.Limit)
	respondMessages(w, r, historyMessageViews(rows), err)
}
func (h *Handler) pathOwner(r *http.Request) (auth.Identity, bool) {
	id, _ := auth.GetIdentity(r.Context())
	path, err := strconv.ParseInt(r.PathValue("userId"), 10, 64)
	return id, err == nil && path == id.UserID
}
func (h *Handler) notifications(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathOwner(r)
	if !ok {
		fail(w, ErrForbidden)
		return
	}
	page := positiveQuery(r, "pageNum", 1)
	size := positiveQuery(r, "pageSize", 20)
	value, err := h.service.Notifications(r.Context(), id.UserID, page, size)
	views := make([]NotificationView, len(value))
	for index, row := range value {
		views[index] = NotificationView{ID: row.Id, MessageID: row.MessageId, Type: row.Type, Content: json.RawMessage(row.Content), CreatedTime: row.CreatedTime.UTC()}
	}
	respond(w, views, err)
}
func (h *Handler) notificationCount(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathOwner(r)
	if !ok {
		fail(w, ErrForbidden)
		return
	}
	count, err := h.service.NotificationCount(r.Context(), id.UserID)
	respond(w, map[string]int64{"count": count}, err)
}
func (h *Handler) markOne(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathOwner(r)
	notificationID, err := strconv.ParseInt(r.PathValue("notificationId"), 10, 64)
	if !ok || err != nil {
		fail(w, ErrForbidden)
		return
	}
	count, err := h.service.MarkNotifications(r.Context(), id.UserID, []int64{notificationID})
	respond(w, map[string]int64{"updated": count}, err)
}
func (h *Handler) markBatch(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathOwner(r)
	if !ok {
		fail(w, ErrForbidden)
		return
	}
	var body struct {
		NotificationIDs []int64 `json:"notificationIds"`
	}
	if !decode(w, r, &body) {
		return
	}
	count, err := h.service.MarkNotifications(r.Context(), id.UserID, body.NotificationIDs)
	respond(w, map[string]int64{"updated": count}, err)
}
func (h *Handler) markAll(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathOwner(r)
	if !ok {
		fail(w, ErrForbidden)
		return
	}
	count, err := h.service.MarkAllNotifications(r.Context(), id.UserID)
	respond(w, map[string]int64{"updated": count}, err)
}
func positiveQuery(r *http.Request, name string, fallback int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}
func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		fail(w, ErrInvalidCursor)
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		fail(w, ErrInvalidCursor)
		return false
	}
	return true
}
func respond(w http.ResponseWriter, value any, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	write(w, http.StatusOK, appcommon.Success(value))
}
func respondMessages(w http.ResponseWriter, r *http.Request, value any, err error) {
	if err != nil || !wireid.HTTPStringIDs(r) {
		respond(w, value, err)
		return
	}
	payload, err := json.Marshal(value)
	if err == nil {
		payload, err = wireid.StringIDs(payload)
	}
	respond(w, json.RawMessage(payload), err)
}
func fail(w http.ResponseWriter, err error) {
	code := appcommon.SystemError
	status := http.StatusInternalServerError
	if appcommon.CodeOf(err).Code == appcommon.NoAuthError.Code {
		code = appcommon.NoAuthError
		status = http.StatusUnauthorized
	} else if errors.Is(err, ErrForbidden) {
		code = appcommon.ForbiddenError
		status = http.StatusForbidden
	} else if errors.Is(err, ErrInvalidCursor) || errors.Is(err, ErrACKBeyondKnownMessage) {
		code = appcommon.InvalidParameter
		status = http.StatusBadRequest
	}
	write(w, status, appcommon.Response[any]{Code: code.Code, Message: code.Message})
}
func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func messageViews(rows []generated.Message) []MessageView {
	values := make([]MessageView, len(rows))
	for index, row := range rows {
		values[index] = MessageView{MessageID: row.MessageId, ClientMessageID: row.ClientMessageId.String, SessionID: row.SessionId, SenderID: row.SenderId, Type: row.Type, Content: row.Content, ReplyID: row.ReplyId.Int64, SessionType: row.SessionType, CreatedTime: row.CreatedTime.UTC()}
	}
	return values
}

func historyMessageViews(rows []HistoryMessage) []MessageView {
	values := make([]MessageView, len(rows))
	for index, row := range rows {
		message := row.Message
		values[index] = MessageView{MessageID: message.MessageId, ClientMessageID: message.ClientMessageId.String, SessionID: message.SessionId, SenderID: message.SenderId, Type: message.Type, Content: message.Content, ReplyID: message.ReplyId.Int64, SessionType: message.SessionType, CreatedTime: message.CreatedTime.UTC(), Delivered: row.Delivered, DeliveredAt: row.DeliveredAt, Read: row.Read}
	}
	return values
}
