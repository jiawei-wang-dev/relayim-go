package service

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/verification"
	"github.com/jiawei-wang-dev/relayim-go/service/user/model"
	"github.com/jiawei-wang-dev/relayim-go/service/user/storage"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type fakeRepository struct {
	mu        sync.Mutex
	users     map[int64]*model.User
	accounts  map[string]int64
	balance   map[int64]int64
	createErr error
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{users: map[int64]*model.User{}, accounts: map[string]int64{}, balance: map[int64]int64{}}
}
func (r *fakeRepository) FindByAccount(_ context.Context, account string) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.accounts[account]
	if !ok {
		return nil, sqlx.ErrNotFound
	}
	copy := *r.users[id]
	return &copy, nil
}
func (r *fakeRepository) FindByID(_ context.Context, id int64) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	user, ok := r.users[id]
	if !ok {
		return nil, sqlx.ErrNotFound
	}
	copy := *user
	return &copy, nil
}
func (r *fakeRepository) CreateUserAndBalance(_ context.Context, user *model.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.createErr != nil {
		return r.createErr
	}
	account := user.Email.String
	if account == "" {
		account = user.Phone.String
	}
	if _, ok := r.accounts[account]; ok {
		return model.ErrDuplicateAccount
	}
	copy := *user
	r.users[user.UserID] = &copy
	r.accounts[account] = user.UserID
	r.balance[user.UserID] = 0
	return nil
}
func (r *fakeRepository) UpdatePassword(_ context.Context, id int64, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[id].PasswordHash = hash
	return nil
}
func (r *fakeRepository) UpdateAvatar(_ context.Context, id int64, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[id].Avatar = sql.NullString{String: value, Valid: true}
	return nil
}
func (r *fakeRepository) GetBalance(_ context.Context, id int64) (int64, error) {
	value, ok := r.balance[id]
	if !ok {
		return 0, sqlx.ErrNotFound
	}
	return value, nil
}
func (*fakeRepository) ListBalanceLogs(context.Context, int64, time.Time, int64, int) (model.BalancePage, error) {
	return model.BalancePage{}, nil
}
func (*fakeRepository) Ping(context.Context) error { return nil }

type fixedIDs struct{ next int64 }

func (g *fixedIDs) NextID() int64 { g.next++; return g.next }

type fixedRealtime struct {
	uri string
	err error
}

func (r fixedRealtime) Locate(string) (string, error) { return r.uri, r.err }

type fakePresigner struct{}

func (fakePresigner) PresignPut(context.Context, string, string, time.Duration) (string, error) {
	return "http://minio/upload", nil
}
func (fakePresigner) Ping(context.Context) error { return nil }
func (fakePresigner) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return "http://minio/private-read", nil
}

func TestUserInfoOwnAvatarPreviewAndLegacyFallback(t *testing.T) {
	f := newFixture(t)
	user := registerUser(t, f, "avatar@example.com")
	target, err := f.service.UploadURL(context.Background(), user.UserID, "face.png", 100)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.service.UpdateAvatar(context.Background(), user.UserID, target.DownloadURL); err != nil {
		t.Fatal(err)
	}
	info, err := f.service.UserInfo(context.Background(), user.UserID)
	if err != nil || info.AvatarPreviewURL != "http://minio/private-read" || info.Avatar != target.DownloadURL {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	f.repo.users[user.UserID].Avatar = sql.NullString{String: "http://legacy.example/avatar.png", Valid: true}
	info, err = f.service.UserInfo(context.Background(), user.UserID)
	if err != nil || info.AvatarPreviewURL != "" {
		t.Fatalf("legacy preview=%q err=%v", info.AvatarPreviewURL, err)
	}
}

func TestPasswordPairValidationRemainsInAuthenticatedService(t *testing.T) {
	f := newFixture(t)
	user := registerUser(t, f, "password-pair@example.com")
	for _, old := range []string{"", "wrong-password"} {
		if err := f.service.UpdatePassword(context.Background(), user.UserID, old, "Relay5678"); !appcommon.IsCode(err, appcommon.InvalidCredential) {
			t.Fatalf("invalid old credential accepted: %v", err)
		}
	}
	for _, next := range []string{"", "short", "Relay1234"} {
		if err := f.service.UpdatePassword(context.Background(), user.UserID, "Relay1234", next); !appcommon.IsCode(err, appcommon.InvalidParameter) {
			t.Fatalf("invalid new password accepted: %v", err)
		}
	}
}

type fixture struct {
	service  *Service
	repo     *fakeRepository
	sessions *auth.MemoryStore
	sender   *verification.CaptureSender
	tokens   *auth.Manager
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	repo := newFakeRepository()
	sessions := auth.NewMemoryStore()
	tokenConfig := auth.TokenConfig{Issuer: "relayim", Audience: "web", SigningKey: strings.Repeat("k", 32), AccessTTL: time.Minute, RefreshTTL: time.Hour, ClockSkew: time.Second, TokenPrefix: "Bearer", TokenSource: "header", SingleLogin: true}
	tokens, _ := auth.NewManager(tokenConfig)
	sender := verification.NewCaptureSender()
	verify, _ := verification.NewService(verification.Config{TTL: time.Minute, SendInterval: 10 * time.Second, MaxAttempts: 3, HashPepper: strings.Repeat("p", 32)}, verification.NewMemoryStore(), sender)
	avatarConfig := storage.Config{Endpoint: "minio:9000", AccessKey: "relayim", SecretKey: "relayim-secret", Bucket: "relayim", PublicURL: "http://localhost:9000", PresignTTL: time.Minute, MaxBytes: 1024, AllowedExtensions: []string{".png"}}
	avatars, _ := storage.NewService(avatarConfig, fakePresigner{})
	service, err := New(Options{Repository: repo, Passwords: auth.PasswordPolicy{MinLength: 8, MaxLength: 72, BcryptCost: 4}, Tokens: tokens, Sessions: sessions, Verification: verify, LoginLimiter: auth.NewMemoryLoginLimiter(5, time.Minute), IDs: &fixedIDs{next: 100}, Avatars: avatars, Realtime: fixedRealtime{uri: "ws://realtime:8090/ws"}, AccessTTL: time.Minute, RefreshTTL: time.Hour, SingleLogin: true})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{service, repo, sessions, sender, tokens}
}
func registerUser(t *testing.T, f fixture, account string) LoginResult {
	t.Helper()
	if _, err := f.service.SendCode(context.Background(), account, verification.PurposeRegister); err != nil {
		t.Fatal(err)
	}
	code := f.sender.Code(account, verification.PurposeRegister)
	result, err := f.service.Register(context.Background(), account, "Relay1234", "Relay1234", code, "Relay User")
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestRegisterCreatesZeroBalanceAndHashesPassword(t *testing.T) {
	f := newFixture(t)
	result := registerUser(t, f, "user@example.com")
	user, _ := f.repo.FindByID(context.Background(), result.UserID)
	if user.PasswordHash == "Relay1234" || auth.VerifyPassword(user.PasswordHash, "Relay1234") != nil {
		t.Fatal("password was not bcrypt hashed")
	}
	if balance, _ := f.repo.GetBalance(context.Background(), result.UserID); balance != 0 {
		t.Fatalf("balance=%d", balance)
	}
	if result.Token == "" || result.RefreshToken == "" || result.WSServerURI == "" {
		t.Fatalf("incomplete login result: %#v", result)
	}
}
func TestDuplicateRegistrationIsConflict(t *testing.T) {
	f := newFixture(t)
	registerUser(t, f, "user@example.com")
	f.repo.createErr = model.ErrDuplicateAccount
	other := "other@example.com"
	_, _ = f.service.SendCode(context.Background(), other, verification.PurposeRegister)
	_, err := f.service.Register(context.Background(), other, "Relay1234", "Relay1234", f.sender.Code(other, verification.PurposeRegister), "Other")
	if !appcommon.IsCode(err, appcommon.ConflictError) {
		t.Fatalf("duplicate error=%v", err)
	}
}
func TestLoginRefreshReplayLogoutAndPasswordRevocation(t *testing.T) {
	f := newFixture(t)
	registered := registerUser(t, f, "user@example.com")
	login, err := f.service.LoginPassword(context.Background(), "user@example.com", "Relay1234")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.LoginPassword(context.Background(), "user@example.com", "wrong123"); !appcommon.IsCode(err, appcommon.InvalidCredential) {
		t.Fatalf("bad login=%v", err)
	}
	next, err := f.service.Refresh(context.Background(), login.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.Refresh(context.Background(), login.RefreshToken); !appcommon.IsCode(err, appcommon.InvalidToken) {
		t.Fatalf("refresh replay=%v", err)
	}
	claims, _ := f.tokens.ParseAccess(next.AccessToken)
	if err = f.service.UpdatePassword(context.Background(), registered.UserID, "Relay1234", "Relay5678"); err != nil {
		t.Fatal(err)
	}
	if _, err = f.sessions.FindAccess(context.Background(), claims.ID); err == nil {
		t.Fatal("password update left session active")
	}
	again, err := f.service.LoginPassword(context.Background(), "user@example.com", "Relay5678")
	if err != nil {
		t.Fatal(err)
	}
	claims, _ = f.tokens.ParseAccess(again.Token)
	identity := auth.Identity{UserID: registered.UserID, SessionID: claims.SessionID}
	if err = f.service.Logout(context.Background(), identity); err != nil {
		t.Fatal(err)
	}
	if err = f.service.Logout(context.Background(), identity); err != nil {
		t.Fatalf("logout not idempotent: %v", err)
	}
	if _, err = f.sessions.FindAccess(context.Background(), claims.ID); err == nil {
		t.Fatal("logout left token active")
	}
}
func TestBalanceRejectsPathIdentityMismatch(t *testing.T) {
	f := newFixture(t)
	registered := registerUser(t, f, "user@example.com")
	if _, err := f.service.Balance(context.Background(), registered.UserID, registered.UserID+1); !appcommon.IsCode(err, appcommon.ForbiddenError) {
		t.Fatalf("balance auth=%v", err)
	}
}
