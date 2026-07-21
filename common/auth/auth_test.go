package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func testTokenConfig() TokenConfig {
	return TokenConfig{Issuer: "relayim", Audience: "relayim-clients", SigningKey: strings.Repeat("k", 32), AccessTTL: 15 * time.Minute, RefreshTTL: 24 * time.Hour, ClockSkew: time.Second, TokenPrefix: "Bearer", TokenSource: "header", SingleLogin: true}
}
func TestPasswordUsesBcryptAndVerifies(t *testing.T) {
	policy := PasswordPolicy{MinLength: 8, MaxLength: 72, BcryptCost: 4}
	hash, err := HashPassword("Relay1234", policy)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "Relay1234" || !strings.HasPrefix(hash, "$2") {
		t.Fatalf("password was not bcrypt hashed: %q", hash)
	}
	if VerifyPassword(hash, "Relay1234") != nil {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "wrong123") == nil {
		t.Fatal("invalid password accepted")
	}
	second, err := HashPassword("Relay1234", policy)
	if err != nil {
		t.Fatal(err)
	}
	if second == hash {
		t.Fatal("bcrypt reused a salt")
	}
}
func TestPasswordPolicyRejectsWeakPassword(t *testing.T) {
	policy := PasswordPolicy{MinLength: 8, MaxLength: 72, BcryptCost: 4}
	for _, password := range []string{"short1", "onlyletters", "12345678"} {
		if _, err := HashPassword(password, policy); err == nil {
			t.Fatalf("accepted weak password %q", password)
		}
	}
}
func TestTokenIssueParseAndRotation(t *testing.T) {
	manager, err := NewManager(testTokenConfig())
	if err != nil {
		t.Fatal(err)
	}
	first, err := manager.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := manager.ParseAccess(first.AccessToken)
	if err != nil || claims.Subject != "42" {
		t.Fatalf("parse: %#v %v", claims, err)
	}
	second, err := manager.Rotate(42, first.Session.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if first.AccessToken == second.AccessToken || first.RefreshToken == second.RefreshToken || first.Session.RefreshHash == second.Session.RefreshHash {
		t.Fatal("rotation reused token material")
	}
	if second.Session.SessionID != first.Session.SessionID {
		t.Fatal("rotation changed session identity")
	}
	if _, err = manager.ParseAccess(first.RefreshToken); err == nil {
		t.Fatal("refresh token accepted as access token")
	}
}
func TestMemoryStoreRefreshReplayAndLogout(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	manager, _ := NewManager(testTokenConfig())
	first, _ := manager.Issue(5)
	if err := store.Create(ctx, first.Session, time.Minute, time.Hour, true); err != nil {
		t.Fatal(err)
	}
	next, _ := manager.Rotate(5, first.Session.SessionID)
	if err := store.Rotate(ctx, first.Session.RefreshHash, next.Session, time.Minute, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := store.Rotate(ctx, first.Session.RefreshHash, next.Session, time.Minute, time.Hour); err != ErrRefreshReplayed {
		t.Fatalf("replay error = %v", err)
	}
	if _, err := store.FindAccess(ctx, first.Session.AccessJTI); err == nil {
		t.Fatal("old access remained active")
	}
	if err := store.Revoke(ctx, 5, next.Session.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FindAccess(ctx, next.Session.AccessJTI); err == nil {
		t.Fatal("logout left access active")
	}
}
func TestMemoryStoreSupportsMultipleSessionsWhenSingleLoginDisabled(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	manager, _ := NewManager(testTokenConfig())
	first, _ := manager.Issue(5)
	second, _ := manager.Issue(5)
	_ = store.Create(ctx, first.Session, time.Minute, time.Hour, false)
	_ = store.Create(ctx, second.Session, time.Minute, time.Hour, false)
	if _, err := store.FindAccess(ctx, first.Session.AccessJTI); err != nil {
		t.Fatal(err)
	}
	if err := store.Revoke(ctx, 5, first.Session.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FindAccess(ctx, first.Session.AccessJTI); err == nil {
		t.Fatal("revoked session remained active")
	}
	if _, err := store.FindAccess(ctx, second.Session.AccessJTI); err != nil {
		t.Fatal("revoking one session removed another")
	}
}
func TestSingleLoginRevokesAllPriorSessions(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	manager, _ := NewManager(testTokenConfig())
	first, _ := manager.Issue(5)
	second, _ := manager.Issue(5)
	replacement, _ := manager.Issue(5)
	_ = store.Create(ctx, first.Session, time.Minute, time.Hour, false)
	_ = store.Create(ctx, second.Session, time.Minute, time.Hour, false)
	_ = store.Create(ctx, replacement.Session, time.Minute, time.Hour, true)
	for _, pair := range []TokenPair{first, second} {
		if _, err := store.FindAccess(ctx, pair.Session.AccessJTI); err == nil {
			t.Fatal("single login left prior access active")
		}
		if _, err := store.FindRefresh(ctx, pair.Session.RefreshHash); err == nil {
			t.Fatal("single login left prior refresh active")
		}
	}
}

func TestSignedIdentityStripsSpoofedHeaders(t *testing.T) {
	signer, _ := NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	request := &http.Request{Method: http.MethodGet, URL: &url.URL{Path: "/api/user/getUserInfo"}, Header: http.Header{"X-User-Id": []string{"999"}, HeaderUserID: []string{"999"}}}
	if err := signer.Inject(request, Identity{UserID: 7, SessionID: "session"}); err != nil {
		t.Fatal(err)
	}
	identity, err := signer.Verify(request)
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != 7 || request.Header.Get("X-User-Id") != "7" {
		t.Fatalf("spoofed identity survived: %#v", request.Header)
	}
	request.URL.Path = "/api/user/logout"
	if _, err = signer.Verify(request); err == nil {
		t.Fatal("signature accepted for another path")
	}
}
