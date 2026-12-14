package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/verification"
	"github.com/jiawei-wang-dev/relayim-go/service/user/model"
	"github.com/jiawei-wang-dev/relayim-go/service/user/storage"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var phonePattern = regexp.MustCompile(`^\+?[1-9][0-9]{7,14}$`)

type IDGenerator interface{ NextID() int64 }
type RealtimeLocator interface{ Locate(string) (string, error) }

type Service struct {
	repo        model.Repository
	passwords   auth.PasswordPolicy
	tokens      *auth.Manager
	sessions    auth.SessionStore
	verify      *verification.Service
	limiter     auth.LoginLimiter
	ids         IDGenerator
	avatars     *storage.Service
	realtime    RealtimeLocator
	accessTTL   time.Duration
	refreshTTL  time.Duration
	singleLogin bool
	now         func() time.Time
}

type Options struct {
	Repository   model.Repository
	Passwords    auth.PasswordPolicy
	Tokens       *auth.Manager
	Sessions     auth.SessionStore
	Verification *verification.Service
	LoginLimiter auth.LoginLimiter
	IDs          IDGenerator
	Avatars      *storage.Service
	Realtime     RealtimeLocator
	AccessTTL    time.Duration
	RefreshTTL   time.Duration
	SingleLogin  bool
}

func New(options Options) (*Service, error) {
	if options.Repository == nil || options.Tokens == nil || options.Sessions == nil || options.Verification == nil || options.LoginLimiter == nil || options.IDs == nil || options.Avatars == nil || options.Realtime == nil {
		return nil, errors.New("initialize user service: all dependencies are required")
	}
	if err := options.Passwords.Validate(); err != nil {
		return nil, fmt.Errorf("initialize user service: %w", err)
	}
	if options.AccessTTL <= 0 || options.RefreshTTL <= options.AccessTTL {
		return nil, errors.New("initialize user service: invalid token TTLs")
	}
	return &Service{repo: options.Repository, passwords: options.Passwords, tokens: options.Tokens, sessions: options.Sessions, verify: options.Verification, limiter: options.LoginLimiter, ids: options.IDs, avatars: options.Avatars, realtime: options.Realtime, accessTTL: options.AccessTTL, refreshTTL: options.RefreshTTL, singleLogin: options.SingleLogin, now: time.Now}, nil
}

type LoginResult struct {
	ChatVersion  int32  `json:"chatVersion,omitempty"`
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	Avatar       string `json:"avatar"`
	Gender       int64  `json:"gender"`
	Description  string `json:"description"`
	Token        string `json:"token"`
	RefreshToken string `json:"refreshToken"`
	WSServerURI  string `json:"wsServerUri"`
}
type UserInfo struct {
	UserID           int64  `json:"userId"`
	Nickname         string `json:"nickname"`
	Avatar           string `json:"avatar"`
	Description      string `json:"description"`
	Account          string `json:"account"`
	Gender           int64  `json:"gender"`
	AvatarPreviewURL string `json:"avatarPreviewUrl,omitempty"`
}
type BalanceLog struct {
	BalanceLogID int64  `json:"balanceLogId"`
	Amount       int64  `json:"amount"`
	Type         int64  `json:"type"`
	RelatedID    int64  `json:"relatedId"`
	CreatedTime  string `json:"createdTime"`
}
type BalancePage struct {
	Items                  []BalanceLog `json:"items"`
	NextBeforeCreatedTime  string       `json:"nextBeforeCreatedTime,omitempty"`
	NextBeforeBalanceLogID int64        `json:"nextBeforeBalanceLogId,omitempty"`
}

func (s *Service) SendCode(ctx context.Context, account string, purpose verification.Purpose) (string, error) {
	if _, _, err := parseAccount(account); err != nil {
		return "", appcommon.NewError(appcommon.InvalidParameter)
	}
	id, err := s.verify.Send(ctx, account, purpose)
	if errors.Is(err, verification.ErrTooFrequent) {
		return "", appcommon.NewError(appcommon.RateLimitError)
	}
	if err != nil {
		return "", appcommon.WrapError(appcommon.DependencyError, err)
	}
	return id, nil
}

func (s *Service) Register(ctx context.Context, account, password, confirm, code, nickname string) (LoginResult, error) {
	phone, email, err := parseAccount(account)
	if err != nil || strings.TrimSpace(nickname) == "" || len([]rune(nickname)) > 128 {
		return LoginResult{}, appcommon.NewError(appcommon.InvalidParameter)
	}
	if password != confirm {
		return LoginResult{}, appcommon.NewErrorWithMessage(appcommon.InvalidParameter, "两次密码不一致")
	}
	if err = s.verify.Verify(ctx, account, verification.PurposeRegister, code); err != nil {
		return LoginResult{}, appcommon.NewError(appcommon.InvalidCredential)
	}
	hash, err := auth.HashPassword(password, s.passwords)
	if err != nil {
		return LoginResult{}, appcommon.NewErrorWithMessage(appcommon.InvalidParameter, err.Error())
	}
	now := s.now().UTC()
	user := &model.User{UserID: s.ids.NextID(), Phone: nullable(phone), Email: nullable(email), PasswordHash: hash, Nickname: strings.TrimSpace(nickname), Gender: 2, State: 0, CreatedTime: now, UpdatedTime: now}
	if err = s.repo.CreateUserAndBalance(ctx, user); errors.Is(err, model.ErrDuplicateAccount) {
		return LoginResult{}, appcommon.NewError(appcommon.ConflictError)
	} else if err != nil {
		return LoginResult{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	return s.issue(ctx, user)
}

func (s *Service) LoginPassword(ctx context.Context, account, password string) (LoginResult, error) {
	if err := s.limiter.Check(ctx, account); err != nil {
		return LoginResult{}, appcommon.NewError(appcommon.RateLimitError)
	}
	if _, _, err := parseAccount(account); err != nil {
		return LoginResult{}, appcommon.NewError(appcommon.InvalidCredential)
	}
	user, err := s.repo.FindByAccount(ctx, strings.ToLower(strings.TrimSpace(account)))
	if err != nil {
		_ = s.limiter.Failure(ctx, account)
		return LoginResult{}, credentialError(err)
	}
	if user.State != 0 || auth.VerifyPassword(user.PasswordHash, password) != nil {
		_ = s.limiter.Failure(ctx, account)
		return LoginResult{}, appcommon.NewError(appcommon.InvalidCredential)
	}
	if err = s.limiter.Success(ctx, account); err != nil {
		return LoginResult{}, appcommon.WrapError(appcommon.DependencyError, err)
	}
	return s.issue(ctx, user)
}

func (s *Service) LoginCode(ctx context.Context, account, code string) (LoginResult, error) {
	if _, _, err := parseAccount(account); err != nil {
		return LoginResult{}, appcommon.NewError(appcommon.InvalidCredential)
	}
	if err := s.verify.Verify(ctx, account, verification.PurposeLogin, code); err != nil {
		return LoginResult{}, appcommon.NewError(appcommon.InvalidCredential)
	}
	user, err := s.repo.FindByAccount(ctx, strings.ToLower(strings.TrimSpace(account)))
	if err != nil || user.State != 0 {
		return LoginResult{}, appcommon.NewError(appcommon.InvalidCredential)
	}
	return s.issue(ctx, user)
}

func (s *Service) issue(ctx context.Context, user *model.User) (LoginResult, error) {
	pair, err := s.tokens.Issue(user.UserID)
	if err != nil {
		return LoginResult{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	if err = s.sessions.Create(ctx, pair.Session, s.accessTTL, s.refreshTTL, s.singleLogin); err != nil {
		return LoginResult{}, appcommon.WrapError(appcommon.DependencyError, err)
	}
	uri, _ := s.realtime.Locate(pair.Session.SessionID)
	return loginResult(user, pair, uri), nil
}

func (s *Service) Refresh(ctx context.Context, raw string) (auth.TokenPair, error) {
	hash := auth.HashRefreshToken(strings.TrimSpace(raw))
	old, err := s.sessions.FindRefresh(ctx, hash)
	if err != nil {
		return auth.TokenPair{}, appcommon.NewError(appcommon.InvalidToken)
	}
	next, err := s.tokens.Rotate(old.UserID, old.SessionID)
	if err != nil {
		return auth.TokenPair{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	if err = s.sessions.Rotate(ctx, hash, next.Session, s.accessTTL, s.refreshTTL); err != nil {
		return auth.TokenPair{}, appcommon.NewError(appcommon.InvalidToken)
	}
	return next, nil
}
func (s *Service) Logout(ctx context.Context, identity auth.Identity) error {
	if err := s.sessions.Revoke(ctx, identity.UserID, identity.SessionID); err != nil {
		return appcommon.WrapError(appcommon.DependencyError, err)
	}
	return nil
}
func (s *Service) UserInfo(ctx context.Context, userID int64) (UserInfo, error) {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return UserInfo{}, notFound(err)
	}
	info := userInfo(user)
	if user.Avatar.String != "" {
		// Preview failure must not prevent reading account details (legacy avatars
		// can predate the current owned-object policy).
		info.AvatarPreviewURL, _ = s.avatars.PreviewURL(ctx, userID, user.Avatar.String)
	}
	return info, nil
}
func (s *Service) UpdatePassword(ctx context.Context, userID int64, oldPassword, newPassword string) error {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return notFound(err)
	}
	if auth.VerifyPassword(user.PasswordHash, oldPassword) != nil {
		return appcommon.NewError(appcommon.InvalidCredential)
	}
	if auth.VerifyPassword(user.PasswordHash, newPassword) == nil {
		return appcommon.NewErrorWithMessage(appcommon.InvalidParameter, "新密码不能与旧密码相同")
	}
	hash, err := auth.HashPassword(newPassword, s.passwords)
	if err != nil {
		return appcommon.NewErrorWithMessage(appcommon.InvalidParameter, err.Error())
	}
	if err = s.repo.UpdatePassword(ctx, userID, hash); err != nil {
		return appcommon.WrapError(appcommon.SystemError, err)
	}
	if err = s.sessions.RevokeUser(ctx, userID); err != nil {
		return appcommon.WrapError(appcommon.DependencyError, err)
	}
	return nil
}
func (s *Service) RealtimeURI(sessionID string) (string, error) {
	uri, err := s.realtime.Locate(sessionID)
	if err != nil {
		return "", appcommon.WrapError(appcommon.DependencyError, err)
	}
	return uri, nil
}
func (s *Service) UploadURL(ctx context.Context, userID int64, fileName string, fileSize int64) (storage.Target, error) {
	upload, err := s.avatars.PresignAvatar(ctx, userID, fileName, fileSize)
	if err != nil {
		return storage.Target{}, appcommon.NewErrorWithMessage(appcommon.InvalidParameter, err.Error())
	}
	return upload, nil
}
func (s *Service) UpdateAvatar(ctx context.Context, userID int64, uri string) error {
	validated, err := s.avatars.ValidateAvatarURI(userID, uri)
	if err != nil {
		return appcommon.NewErrorWithMessage(appcommon.InvalidParameter, err.Error())
	}
	if err := s.repo.UpdateAvatar(ctx, userID, validated); err != nil {
		return appcommon.WrapError(appcommon.SystemError, err)
	}
	return nil
}
func (s *Service) Balance(ctx context.Context, identityUserID, pathUserID int64) (int64, error) {
	if identityUserID != pathUserID {
		return 0, appcommon.NewError(appcommon.ForbiddenError)
	}
	value, err := s.repo.GetBalance(ctx, pathUserID)
	if err != nil {
		return 0, notFound(err)
	}
	return value, nil
}
func (s *Service) BalanceLogs(ctx context.Context, identityUserID, pathUserID int64, before time.Time, beforeID int64, limit int) (BalancePage, error) {
	if identityUserID != pathUserID {
		return BalancePage{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	page, err := s.repo.ListBalanceLogs(ctx, pathUserID, before, beforeID, limit)
	if err != nil {
		return BalancePage{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	out := BalancePage{Items: make([]BalanceLog, 0, len(page.Items))}
	for _, item := range page.Items {
		out.Items = append(out.Items, BalanceLog{BalanceLogID: item.ID, Amount: item.Amount, Type: item.Type, RelatedID: item.RelatedID.Int64, CreatedTime: item.CreatedTime.UTC().Format(time.RFC3339Nano)})
	}
	if !page.NextCreatedTime.IsZero() {
		out.NextBeforeCreatedTime = page.NextCreatedTime.UTC().Format(time.RFC3339Nano)
		out.NextBeforeBalanceLogID = page.NextID
	}
	return out, nil
}

func parseAccount(account string) (phone, email string, err error) {
	value := strings.ToLower(strings.TrimSpace(account))
	if phonePattern.MatchString(value) {
		return value, "", nil
	}
	address, e := mail.ParseAddress(value)
	if e == nil && address.Address == value && strings.Contains(value, "@") {
		return "", value, nil
	}
	return "", "", errors.New("account must be an email address or international phone number")
}
func nullable(value string) sql.NullString { return sql.NullString{String: value, Valid: value != ""} }
func accountOf(user *model.User) string {
	if user.Email.Valid {
		return user.Email.String
	}
	return user.Phone.String
}
func loginResult(user *model.User, pair auth.TokenPair, uri string) LoginResult {
	return LoginResult{ChatVersion: 1, UserID: user.UserID, Account: maskAccount(accountOf(user)), Nickname: user.Nickname, Avatar: user.Avatar.String, Gender: user.Gender, Description: user.Description.String, Token: pair.AccessToken, RefreshToken: pair.RefreshToken, WSServerURI: uri}
}
func userInfo(user *model.User) UserInfo {
	return UserInfo{UserID: user.UserID, Nickname: user.Nickname, Avatar: user.Avatar.String, Description: user.Description.String, Account: maskAccount(accountOf(user)), Gender: user.Gender}
}
func maskAccount(value string) string {
	if at := strings.IndexByte(value, '@'); at > 0 {
		visible := 1
		if at > 2 {
			visible = 2
		}
		return value[:visible] + "***" + value[at:]
	}
	if len(value) > 7 {
		return value[:3] + "****" + value[len(value)-4:]
	}
	return "***"
}
func credentialError(err error) error {
	if errors.Is(err, sqlx.ErrNotFound) {
		return appcommon.NewError(appcommon.InvalidCredential)
	}
	return appcommon.WrapError(appcommon.SystemError, err)
}
func notFound(err error) error {
	if errors.Is(err, sqlx.ErrNotFound) {
		return appcommon.NewError(appcommon.NotFoundError)
	}
	return appcommon.WrapError(appcommon.SystemError, err)
}
