package redpacket

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
)

type Handler struct {
	service *Service
	signer  *auth.IdentitySigner
	ready   func() bool
}

func NewHandler(service *Service, signer *auth.IdentitySigner, ready func() bool) (http.Handler, error) {
	if service == nil || signer == nil || ready == nil {
		return nil, errors.New("red packet HTTP dependencies are required")
	}
	h := &Handler{service: service, signer: signer, ready: ready}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, appcommon.Success(map[string]string{"status": "ok"}))
	})
	mux.HandleFunc("GET /readyz", h.readiness)
	mux.Handle("POST /api/chat/redPacket/send", h.protected(http.HandlerFunc(h.send)))
	mux.Handle("POST /api/chat/redPacket/receive", h.protected(http.HandlerFunc(h.receive)))
	mux.Handle("GET /api/chat/redPacket/", h.protected(http.HandlerFunc(h.detail)))
	mux.Handle("GET /api/chat/redPacket/basic", h.protected(http.HandlerFunc(h.basic)))
	return mux, nil
}
func (h *Handler) protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, err := h.signer.Verify(r)
		if err != nil {
			writeFailure(w, http.StatusUnauthorized, appcommon.NoAuthError)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), identity)))
	})
}
func (h *Handler) readiness(w http.ResponseWriter, _ *http.Request) {
	if !h.ready() {
		writeFailure(w, http.StatusServiceUnavailable, appcommon.DependencyError)
		return
	}
	writeJSON(w, http.StatusOK, appcommon.Success(map[string]string{"status": "ready"}))
}
func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.GetIdentity(r.Context())
	var body struct {
		SenderID        int64  `json:"senderId"`
		SessionID       int64  `json:"sessionId"`
		SessionType     int32  `json:"sessionType"`
		ReceiverID      *int64 `json:"receiverId"`
		ClientMessageID string `json:"clientMessageId"`
		Body            struct {
			RedPacketType int32  `json:"redPacketType"`
			TotalAmount   string `json:"totalAmount"`
			TotalCount    int    `json:"totalCount"`
			Wrapper       string `json:"redPacketWrapperText"`
		} `json:"body"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	amount, err := ParseCents(body.Body.TotalAmount)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	receiver := int64(0)
	if body.ReceiverID != nil {
		receiver = *body.ReceiverID
	}
	result, err := h.service.Send(r.Context(), SendRequest{SenderID: identity.UserID, SessionID: body.SessionID, ReceiverID: receiver, SessionType: body.SessionType, ClientRequestID: body.ClientMessageID, Wrapper: body.Body.Wrapper, Kind: body.Body.RedPacketType, TotalAmount: amount, TotalCount: body.Body.TotalCount})
	respondJSON(w, map[string]int64{"redPacketId": result.RedPacketID, "messageId": result.MessageID}, err)
}
func (h *Handler) receive(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.GetIdentity(r.Context())
	var body struct {
		UserID      int64 `json:"userId"`
		RedPacketID int64 `json:"redPacketId"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	result, err := h.service.Receive(r.Context(), identity.UserID, body.RedPacketID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	messages := map[string]string{ClaimSuccess: "恭喜您，领取成功", ClaimDuplicate: "您已经领取过该红包了", ClaimEmpty: "红包已被领完", ClaimExpired: "红包已过期", ClaimMissing: "红包正在初始化"}
	status := StatusActive
	if result.Completed || result.Code == ClaimEmpty {
		status = StatusCompleted
	} else if result.Code == ClaimExpired {
		status = StatusExpired
	} else if result.Code == ClaimMissing {
		status = -1
	}
	response := map[string]any{"status": status, "message": messages[result.Code]}
	if result.Amount > 0 {
		response["amount"] = FormatCents(result.Amount)
	}
	writeJSON(w, http.StatusOK, appcommon.Success(response))
}
func (h *Handler) packetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.URL.Query().Get("redPacketId"), 10, 64)
	if err != nil || id <= 0 {
		writeServiceError(w, ErrInvalidRequest)
		return 0, false
	}
	return id, true
}
func (h *Handler) basic(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.GetIdentity(r.Context())
	id, ok := h.packetID(w, r)
	if !ok {
		return
	}
	packet, err := h.service.Basic(r.Context(), identity.UserID, id)
	respondJSON(w, basicView(packet), err)
}
func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.GetIdentity(r.Context())
	id, ok := h.packetID(w, r)
	if !ok {
		return
	}
	limit := 10
	if raw := r.URL.Query().Get("pageSize"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeServiceError(w, ErrInvalidRequest)
			return
		}
		limit = parsed
	}
	detail, err := h.service.Detail(r.Context(), identity.UserID, id, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	sender := detail.Profiles[detail.Packet.SenderID]
	records := make([]map[string]any, len(detail.Records))
	for index, record := range detail.Records {
		profile := detail.Profiles[record.ReceiverID]
		records[index] = map[string]any{"receiverId": record.ReceiverID, "receiverNickname": profile.Nickname, "receiverAvatar": profile.Avatar, "amount": FormatCents(record.Amount), "receivedAt": record.ReceivedAt.UTC().Format(time.RFC3339Nano)}
	}
	value := basicView(detail.Packet)
	value["senderId"] = detail.Packet.SenderID
	value["senderNickname"] = sender.Nickname
	value["senderAvatar"] = sender.Avatar
	value["sessionId"] = detail.Packet.SessionID
	value["sessionType"] = detail.Packet.SessionType
	value["redPacketWrapperText"] = detail.Packet.Wrapper
	value["receiveRecords"] = records
	writeJSON(w, http.StatusOK, appcommon.Success(value))
}
func basicView(packet Packet) map[string]any {
	return map[string]any{"redPacketId": packet.RedPacketID, "redPacketType": packet.Kind, "totalAmount": FormatCents(packet.TotalAmount), "totalCount": packet.TotalCount, "receivedCount": packet.ReceivedCount, "receivedAmount": FormatCents(packet.ReceivedAmount), "status": packet.Status, "createdTime": packet.CreatedTime.UTC().Format(time.RFC3339Nano)}
}
func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeServiceError(w, ErrInvalidRequest)
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeServiceError(w, ErrInvalidRequest)
		return false
	}
	return true
}
func respondJSON(w http.ResponseWriter, value any, err error) {
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, appcommon.Success(value))
}
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidRequest), errors.Is(err, ErrInvalidAmount):
		writeFailure(w, http.StatusBadRequest, appcommon.InvalidParameter)
	case errors.Is(err, ErrInsufficientBalance):
		writeFailure(w, http.StatusConflict, appcommon.ConflictError)
	case errors.Is(err, ErrRedPacketNotFound):
		writeFailure(w, http.StatusNotFound, appcommon.NotFoundError)
	default:
		writeFailure(w, http.StatusInternalServerError, appcommon.SystemError)
	}
}
func writeFailure(w http.ResponseWriter, status int, code appcommon.ErrorCode) {
	writeJSON(w, status, appcommon.Response[any]{Code: code.Code, Message: code.Message})
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
