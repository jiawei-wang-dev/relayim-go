package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/verification"
	userservice "github.com/jiawei-wang-dev/relayim-go/service/user/service"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
)

type Handler struct {
	service *userservice.Service
	social  *social.Service
	chat    http.Handler
	signer  *auth.IdentitySigner
}

func NewHandler(service *userservice.Service, signer *auth.IdentitySigner) (http.Handler, error) {
	if service == nil || signer == nil {
		return nil, errors.New("user API dependencies are required")
	}
	handler := &Handler{service: service, signer: signer}
	return handler.routes(), nil
}

// NewHandlerWithSocial mounts the signed account, relationship and conversation handlers.
func NewHandlerWithSocial(service *userservice.Service, socialService *social.Service, signer *auth.IdentitySigner, chat http.Handler) (http.Handler, error) {
	if service == nil || socialService == nil || signer == nil || chat == nil {
		return nil, errors.New("user API and social dependencies are required")
	}
	h := &Handler{service: service, social: socialService, signer: signer, chat: chat}
	return h.routes(), nil
}

func (h *Handler) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("GET /readyz", h.health)
	mux.HandleFunc("GET /api/user/sendCaptcha", h.sendCaptcha)
	mux.HandleFunc("POST /api/user/loginPassword", h.loginPassword)
	mux.HandleFunc("POST /api/user/loginCode", h.loginCode)
	mux.HandleFunc("POST /api/user/register", h.register)
	mux.HandleFunc("POST /api/user/auth/refresh", h.refresh)
	mux.Handle("POST /api/user/logout", h.protected(http.HandlerFunc(h.logout)))
	mux.Handle("GET /api/user/getUserInfo", h.protected(http.HandlerFunc(h.getUserInfo)))
	mux.Handle("POST /api/user/updatePassword", h.protected(http.HandlerFunc(h.updatePassword)))
	mux.Handle("GET /api/user/refresh/uri", h.protected(http.HandlerFunc(h.refreshURI)))
	mux.Handle("GET /api/user/uploadUrl", h.protected(http.HandlerFunc(h.uploadURL)))
	mux.Handle("POST /api/user/update/avatar", h.protected(http.HandlerFunc(h.updateAvatar)))
	mux.Handle("GET /api/user/balance/{userId}", h.protected(http.HandlerFunc(h.balance)))
	mux.Handle("GET /api/user/balanceDetail/{userId}", h.protected(http.HandlerFunc(h.balanceDetail)))
	if h.chat != nil {
		mux.Handle("/api/user/chat/", h.protected(h.chat))
	}
	if h.social != nil {
		h.registerSocialRoutes(mux)
	}
	return mux
}

func (h *Handler) registerSocialRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/contact/{userId}/user/search", h.protected(http.HandlerFunc(h.searchUser)))
	mux.Handle("GET /api/contact/{userId}/friend", h.protected(http.HandlerFunc(h.getFriends)))
	mux.Handle("POST /api/contact/{userId}/friend/{receiveuserId}", h.protected(http.HandlerFunc(h.sendFriendRequest)))
	mux.Handle("GET /api/contact/{userId}/apply", h.protected(http.HandlerFunc(h.getApplyList)))
	mux.Handle("GET /api/contact/{userId}/applyCount", h.protected(http.HandlerFunc(h.getUnreadApplyCount)))
	mux.Handle("DELETE /api/contact/{userId}/friend/{receiveuserId}", h.protected(http.HandlerFunc(h.deleteFriend)))
	mux.Handle("POST /api/contact/{userId}/block/{receiveuserId}", h.protected(http.HandlerFunc(h.blockFriend)))
	mux.Handle("DELETE /api/contact/{userId}/block/{receiveuserId}", h.protected(http.HandlerFunc(h.unblockFriend)))
	mux.Handle("POST /api/contact/{userId}/application/{status}", h.protected(http.HandlerFunc(h.modifyFriendApplicationStatus)))
	mux.Handle("GET /api/contact/{userId}/friend/{friendId}", h.protected(http.HandlerFunc(h.getFriendDetail)))
	mux.Handle("POST /api/group", h.protected(http.HandlerFunc(h.createGroup)))
	mux.Handle("POST /api/group/invite", h.protected(http.HandlerFunc(h.inviteGroup)))
	mux.Handle("POST /api/group/kick", h.protected(http.HandlerFunc(h.kickGroupMembers)))
	mux.Handle("POST /api/group/exit", h.protected(http.HandlerFunc(h.exitGroup)))
	mux.Handle("GET /api/group/{tail...}", h.protected(http.HandlerFunc(h.dispatchGroupRead)))
}

func (h *Handler) dispatchGroupRead(writer http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.Trim(request.PathValue("tail"), "/"), "/")
	switch {
	case len(parts) == 2 && parts[0] == "user":
		request.SetPathValue("userId", parts[1])
		h.getUserGroups(writer, request)
	case len(parts) == 2 && parts[1] == "members":
		request.SetPathValue("sessionId", parts[0])
		h.getGroupMembers(writer, request)
	case len(parts) == 2 && parts[1] == "count":
		request.SetPathValue("sessionId", parts[0])
		h.getGroupMemberCount(writer, request)
	default:
		writeError(writer, appcommon.NewError(appcommon.NotFoundError))
	}
}

func (h *Handler) protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		identity, err := h.signer.Verify(request)
		if err != nil {
			writeError(writer, appcommon.NewError(appcommon.NoAuthError))
			return
		}
		next.ServeHTTP(writer, request.WithContext(auth.WithIdentity(request.Context(), identity)))
	})
}
func (*Handler) health(writer http.ResponseWriter, _ *http.Request) {
	writeSuccess(writer, map[string]string{"status": "ok"})
}
func (h *Handler) sendCaptcha(writer http.ResponseWriter, request *http.Request) {
	purpose := verification.Purpose(request.URL.Query().Get("purpose"))
	if purpose == "" {
		purpose = verification.PurposeRegister
	}
	id, err := h.service.SendCode(request.Context(), request.URL.Query().Get("account"), purpose)
	respond(writer, id, err)
}
func (h *Handler) loginPassword(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	if !decode(writer, request, &body) {
		return
	}
	value, err := h.service.LoginPassword(request.Context(), body.Account, body.Password)
	respond(writer, value, err)
}
func (h *Handler) loginCode(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Account string `json:"account"`
		Code    string `json:"code"`
	}
	if !decode(writer, request, &body) {
		return
	}
	value, err := h.service.LoginCode(request.Context(), body.Account, body.Code)
	respond(writer, value, err)
}
func (h *Handler) register(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Account         string `json:"account"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
		Code            string `json:"code"`
		Nickname        string `json:"nickname"`
	}
	if !decode(writer, request, &body) {
		return
	}
	value, err := h.service.Register(request.Context(), body.Account, body.Password, body.ConfirmPassword, body.Code, body.Nickname)
	respond(writer, value, err)
}
func (h *Handler) refresh(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decode(writer, request, &body) {
		return
	}
	pair, err := h.service.Refresh(request.Context(), body.RefreshToken)
	respond(writer, map[string]string{"token": pair.AccessToken, "refreshToken": pair.RefreshToken}, err)
}
func (h *Handler) logout(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	respond(writer, true, h.service.Logout(request.Context(), identity))
}
func (h *Handler) getUserInfo(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	value, err := h.service.UserInfo(request.Context(), identity.UserID)
	respond(writer, value, err)
}
func (h *Handler) updatePassword(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	var body struct {
		OldPassword     string `json:"oldPassword"`
		NewPassword     string `json:"newPassword"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if !decode(writer, request, &body) {
		return
	}
	old, next := body.OldPassword, body.NewPassword
	if old == "" && next == "" {
		old, next = body.Password, body.ConfirmPassword
	}
	respond(writer, true, h.service.UpdatePassword(request.Context(), identity.UserID, old, next))
}
func (h *Handler) refreshURI(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	uri, err := h.service.RealtimeURI(identity.SessionID)
	respond(writer, uri, err)
}
func (h *Handler) uploadURL(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	size, err := strconv.ParseInt(request.URL.Query().Get("fileSize"), 10, 64)
	if err != nil {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return
	}
	value, err := h.service.UploadURL(request.Context(), identity.UserID, request.URL.Query().Get("fileName"), size)
	respond(writer, map[string]string{"uploadUrl": value.UploadURL, "downloadUrl": value.DownloadURL}, err)
}
func (h *Handler) updateAvatar(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	var body struct {
		URI string `json:"uri"`
	}
	if !decode(writer, request, &body) {
		return
	}
	respond(writer, true, h.service.UpdateAvatar(request.Context(), identity.UserID, body.URI))
}
func (h *Handler) balance(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathID, err := strconv.ParseInt(request.PathValue("userId"), 10, 64)
	if err != nil {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return
	}
	value, err := h.service.Balance(request.Context(), identity.UserID, pathID)
	respond(writer, map[string]int64{"balance": value}, err)
}
func (h *Handler) balanceDetail(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathID, err := strconv.ParseInt(request.PathValue("userId"), 10, 64)
	if err != nil {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return
	}
	limit := 20
	if raw := request.URL.Query().Get("pageSize"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
			return
		}
	}
	var before time.Time
	if raw := request.URL.Query().Get("beforeCreatedTime"); raw != "" {
		before, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
			return
		}
	}
	beforeID, _ := strconv.ParseInt(request.URL.Query().Get("beforeBalanceLogId"), 10, 64)
	value, err := h.service.BalanceLogs(request.Context(), identity.UserID, pathID, before, beforeID, limit)
	respond(writer, value, err)
}

func (h *Handler) searchUser(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	value, err := h.social.SearchUser(request.Context(), identity.UserID, pathUserID, request.URL.Query().Get("keyword"))
	respond(writer, value, err)
}

func (h *Handler) getFriends(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	page, size, ok := parsePage(writer, request)
	if !ok {
		return
	}
	value, err := h.social.Friends(request.Context(), identity.UserID, pathUserID, page, size, request.URL.Query().Get("key"))
	respond(writer, value, err)
}

func (h *Handler) sendFriendRequest(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	receiverID, ok := parsePathID(writer, request, "receiveuserId")
	if !ok {
		return
	}
	var body struct {
		Message string `json:"msg"`
	}
	if !decode(writer, request, &body) {
		return
	}
	err := h.social.SendFriendRequest(request.Context(), identity.UserID, pathUserID, receiverID, body.Message)
	respond(writer, err == nil, err)
}

func (h *Handler) getApplyList(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	page, size, ok := parsePage(writer, request)
	if !ok {
		return
	}
	value, err := h.social.Applications(request.Context(), identity.UserID, pathUserID, page, size)
	respond(writer, value, err)
}

func (h *Handler) getUnreadApplyCount(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	value, err := h.social.UnreadApplicationCount(request.Context(), identity.UserID, pathUserID)
	respond(writer, map[string]int64{"count": value}, err)
}

func (h *Handler) deleteFriend(writer http.ResponseWriter, request *http.Request) {
	h.friendMutation(writer, request, h.social.DeleteFriend)
}

func (h *Handler) blockFriend(writer http.ResponseWriter, request *http.Request) {
	h.friendMutation(writer, request, h.social.BlockFriend)
}

func (h *Handler) unblockFriend(writer http.ResponseWriter, request *http.Request) {
	h.friendMutation(writer, request, h.social.UnblockFriend)
}

func (h *Handler) friendMutation(writer http.ResponseWriter, request *http.Request, mutate func(context.Context, int64, int64, int64) error) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	friendID, ok := parsePathID(writer, request, "receiveuserId")
	if !ok {
		return
	}
	err := mutate(request.Context(), identity.UserID, pathUserID, friendID)
	respond(writer, err == nil, err)
}

func (h *Handler) modifyFriendApplicationStatus(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	status, err := parseApplicationStatus(request.PathValue("status"))
	if err != nil {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return
	}
	var body struct {
		SenderIDs []string `json:"receiveuserIds"`
	}
	if !decode(writer, request, &body) {
		return
	}
	ids := make([]int64, 0, len(body.SenderIDs))
	for _, raw := range body.SenderIDs {
		id, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || id <= 0 {
			writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
			return
		}
		ids = append(ids, id)
	}
	value, err := h.social.DecideApplications(request.Context(), identity.UserID, pathUserID, ids, status)
	respond(writer, value, err)
}

func (h *Handler) getFriendDetail(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	friendID, ok := parsePathID(writer, request, "friendId")
	if !ok {
		return
	}
	value, err := h.social.FriendDetail(request.Context(), identity.UserID, pathUserID, friendID)
	respond(writer, value, err)
}

func (h *Handler) createGroup(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	var body struct {
		CreatorID int64   `json:"creatorId"`
		MemberIDs []int64 `json:"memberIds"`
	}
	if !decode(writer, request, &body) {
		return
	}
	value, err := h.social.CreateGroup(request.Context(), identity.UserID, body.CreatorID, body.MemberIDs)
	respond(writer, value, err)
}

func (h *Handler) inviteGroup(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	var body struct {
		SessionID  int64   `json:"sessionId"`
		InviterID  int64   `json:"inviterId"`
		InviteeIDs []int64 `json:"inviteeIds"`
	}
	if !decode(writer, request, &body) {
		return
	}
	success, failed, err := h.social.InviteGroup(request.Context(), identity.UserID, body.InviterID, body.SessionID, body.InviteeIDs)
	respond(writer, map[string][]int64{"successIds": success, "failedIds": failed}, err)
}

func (h *Handler) kickGroupMembers(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	var body struct {
		SessionID  string  `json:"sessionId"`
		OperatorID int64   `json:"operatorId"`
		MemberIDs  []int64 `json:"memberIds"`
	}
	if !decode(writer, request, &body) {
		return
	}
	sessionID, err := strconv.ParseInt(body.SessionID, 10, 64)
	if err != nil || sessionID <= 0 {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return
	}
	items, err := h.social.KickGroup(request.Context(), identity.UserID, body.OperatorID, sessionID, body.MemberIDs)
	stringsOut := make([]string, 0, len(items))
	for _, item := range items {
		stringsOut = append(stringsOut, strconv.FormatInt(item, 10))
	}
	respond(writer, map[string][]string{"successIds": stringsOut}, err)
}

func (h *Handler) exitGroup(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	var body struct {
		SessionID int64 `json:"sessionId"`
		UserID    int64 `json:"userId"`
	}
	if !decode(writer, request, &body) {
		return
	}
	err := h.social.ExitGroup(request.Context(), identity.UserID, body.UserID, body.SessionID)
	respond(writer, err == nil, err)
}

func (h *Handler) getGroupMembers(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	sessionID, ok := parsePathID(writer, request, "sessionId")
	if !ok {
		return
	}
	page, size, ok := parsePage(writer, request)
	if !ok {
		return
	}
	value, err := h.social.GroupMembers(request.Context(), identity.UserID, sessionID, page, size)
	respond(writer, value, err)
}

func (h *Handler) getUserGroups(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	pathUserID, ok := parsePathID(writer, request, "userId")
	if !ok {
		return
	}
	page, size, ok := parsePage(writer, request)
	if !ok {
		return
	}
	value, err := h.social.UserGroups(request.Context(), identity.UserID, pathUserID, page, size)
	respond(writer, value, err)
}

func (h *Handler) getGroupMemberCount(writer http.ResponseWriter, request *http.Request) {
	identity, _ := auth.GetIdentity(request.Context())
	sessionID, ok := parsePathID(writer, request, "sessionId")
	if !ok {
		return
	}
	value, err := h.social.GroupMemberCount(request.Context(), identity.UserID, sessionID)
	respond(writer, map[string]int64{"memberCount": value}, err)
}

func parsePathID(writer http.ResponseWriter, request *http.Request, name string) (int64, bool) {
	value, err := strconv.ParseInt(request.PathValue(name), 10, 64)
	if err != nil || value <= 0 {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return 0, false
	}
	return value, true
}

func parsePage(writer http.ResponseWriter, request *http.Request) (int, int, bool) {
	page, size := 1, 20
	var err error
	if raw := request.URL.Query().Get("pageNum"); raw != "" {
		page, err = strconv.Atoi(raw)
	}
	if err == nil {
		if raw := request.URL.Query().Get("pageSize"); raw != "" {
			size, err = strconv.Atoi(raw)
		}
	}
	if err != nil || page < 1 || size < 1 || size > 100 {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return 0, 0, false
	}
	return page, size, true
}

func parseApplicationStatus(raw string) (int64, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "accept", "accepted":
		return social.ApplicationAccepted, nil
	case "2", "reject", "rejected":
		return social.ApplicationRejected, nil
	case "3", "read":
		return social.ApplicationRead, nil
	default:
		return 0, errors.New("unsupported application status")
	}
}

func decode(writer http.ResponseWriter, request *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(writer, appcommon.NewError(appcommon.InvalidParameter))
		return false
	}
	return true
}
func respond(writer http.ResponseWriter, value any, err error) {
	if err != nil {
		writeError(writer, err)
		return
	}
	writeSuccess(writer, value)
}
func writeSuccess(writer http.ResponseWriter, value any) {
	writeJSON(writer, http.StatusOK, appcommon.Success(value))
}
func writeError(writer http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := appcommon.CodeOf(err).Code
	switch {
	case code == appcommon.InvalidParameter.Code:
		status = http.StatusBadRequest
	case code >= 40000 && code < 40100:
		status = http.StatusBadRequest
	case code >= 40100 && code < 40300:
		status = http.StatusUnauthorized
	case code >= 40300 && code < 40400:
		status = http.StatusForbidden
	case code >= 40400 && code < 40500:
		status = http.StatusNotFound
	case code >= 40900 && code < 41000:
		status = http.StatusConflict
	case code >= 42900 && code < 43000:
		status = http.StatusTooManyRequests
	case code == appcommon.DependencyError.Code:
		status = http.StatusServiceUnavailable
	}
	writeJSON(writer, status, appcommon.Failure(err))
}
func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
