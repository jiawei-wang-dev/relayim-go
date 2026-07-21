package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/verification"
	userservice "github.com/jiawei-wang-dev/relayim-go/service/user/service"
)

type Handler struct {
	service *userservice.Service
	signer  *auth.IdentitySigner
}

func NewHandler(service *userservice.Service, signer *auth.IdentitySigner) (http.Handler, error) {
	if service == nil || signer == nil {
		return nil, errors.New("user API dependencies are required")
	}
	handler := &Handler{service, signer}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handler.health)
	mux.HandleFunc("GET /readyz", handler.health)
	mux.HandleFunc("GET /api/user/sendCaptcha", handler.sendCaptcha)
	mux.HandleFunc("POST /api/user/loginPassword", handler.loginPassword)
	mux.HandleFunc("POST /api/user/loginCode", handler.loginCode)
	mux.HandleFunc("POST /api/user/register", handler.register)
	mux.HandleFunc("POST /api/user/auth/refresh", handler.refresh)
	mux.Handle("POST /api/user/logout", handler.protected(http.HandlerFunc(handler.logout)))
	mux.Handle("GET /api/user/getUserInfo", handler.protected(http.HandlerFunc(handler.getUserInfo)))
	mux.Handle("POST /api/user/updatePassword", handler.protected(http.HandlerFunc(handler.updatePassword)))
	mux.Handle("GET /api/user/refresh/uri", handler.protected(http.HandlerFunc(handler.refreshURI)))
	mux.Handle("GET /api/user/uploadUrl", handler.protected(http.HandlerFunc(handler.uploadURL)))
	mux.Handle("POST /api/user/update/avatar", handler.protected(http.HandlerFunc(handler.updateAvatar)))
	mux.Handle("GET /api/user/balance/{userId}", handler.protected(http.HandlerFunc(handler.balance)))
	mux.Handle("GET /api/user/balanceDetail/{userId}", handler.protected(http.HandlerFunc(handler.balanceDetail)))
	return mux, nil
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
