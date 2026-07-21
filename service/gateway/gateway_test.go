package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/discovery"
)

type fixedResolver struct {
	node  discovery.Node
	err   error
	ready bool
}
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func (r fixedResolver) Next() (discovery.Node, error) { return r.node, r.err }
func (r fixedResolver) Ready() bool                   { return r.ready }
func gatewayTokens(t *testing.T) (*auth.Manager, *auth.MemoryStore, *auth.IdentitySigner, auth.TokenPair) {
	t.Helper()
	config := auth.TokenConfig{Issuer: "relayim", Audience: "web", SigningKey: strings.Repeat("k", 32), AccessTTL: time.Minute, RefreshTTL: time.Hour, ClockSkew: time.Second, TokenPrefix: "Bearer", TokenSource: "header", SingleLogin: true}
	manager, err := auth.NewManager(config)
	if err != nil {
		t.Fatal(err)
	}
	store := auth.NewMemoryStore()
	pair, _ := manager.Issue(10)
	_ = store.Create(context.Background(), pair.Session, time.Minute, time.Hour, true)
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	return manager, store, signer, pair
}
func newTestGateway(t *testing.T, upstream string, resolverErr error) (*Gateway, auth.TokenPair) {
	manager, store, signer, pair := gatewayTokens(t)
	gateway, err := New(Config{AllowedOrigins: []string{"https://relayim.example"}, RequestTimeout: time.Second, DialTimeout: time.Second, ResponseHeaderTimeout: time.Second, IdleConnTimeout: time.Second, MaxIdleConns: 10}, manager, store, signer, []Route{{Prefix: "/api/user", Resolver: fixedResolver{node: discovery.Node{ID: "user", Address: upstream}, err: resolverErr, ready: true}}})
	if err != nil {
		t.Fatal(err)
	}
	return gateway, pair
}
func TestGatewayRejectsMissingTokenAndRefreshAsAccess(t *testing.T) {
	gateway, pair := newTestGateway(t, "http://user.internal", nil)
	gateway.transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("unauthenticated request reached upstream")
		return nil, nil
	})
	for _, token := range []string{"", pair.RefreshToken} {
		request := httptest.NewRequest(http.MethodGet, "/api/user/getUserInfo", nil)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		gateway.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d for token %q", response.Code, token)
		}
	}
}
func TestGatewayWhitelistIsExact(t *testing.T) {
	gateway, _ := newTestGateway(t, "http://user.internal", nil)
	for _, request := range []*http.Request{httptest.NewRequest(http.MethodGet, "/api/user/loginPassword", nil), httptest.NewRequest(http.MethodPost, "/api/user/loginPasswordExtra", nil)} {
		response := httptest.NewRecorder()
		gateway.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s status=%d", request.Method, request.URL.Path, response.Code)
		}
	}
}
func TestGatewayRejectsRedisIdentityMismatch(t *testing.T) {
	manager, store, signer, pair := gatewayTokens(t)
	tampered := pair.Session
	tampered.UserID = 99
	if err := store.Create(context.Background(), tampered, time.Minute, time.Hour, false); err != nil {
		t.Fatal(err)
	}
	gateway, err := New(Config{AllowedOrigins: []string{"https://relayim.example"}, RequestTimeout: time.Second, DialTimeout: time.Second, ResponseHeaderTimeout: time.Second, IdleConnTimeout: time.Second, MaxIdleConns: 10}, manager, store, signer, []Route{{Prefix: "/api/user", Resolver: fixedResolver{node: discovery.Node{ID: "user", Address: "http://user.internal"}, ready: true}}})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/user/getUserInfo", nil)
	request.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	response := httptest.NewRecorder()
	gateway.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", response.Code)
	}
}
func TestGatewayOverwritesSpoofedIdentityAndProxies(t *testing.T) {
	manager, store, signer, pair := gatewayTokens(t)
	upstream := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		identity, err := signer.Verify(request)
		if err != nil {
			t.Error(err)
		}
		if identity.UserID != 10 || request.Header.Get("X-User-Id") != "10" {
			t.Errorf("identity = %#v headers=%#v", identity, request.Header)
		}
		_ = json.NewEncoder(writer).Encode(map[string]bool{"ok": true})
	})
	gateway, err := New(Config{AllowedOrigins: []string{"https://relayim.example"}, RequestTimeout: time.Second, DialTimeout: time.Second, ResponseHeaderTimeout: time.Second, IdleConnTimeout: time.Second, MaxIdleConns: 10}, manager, store, signer, []Route{{Prefix: "/api/user", Resolver: fixedResolver{node: discovery.Node{ID: "user", Address: "http://user.internal"}, ready: true}}})
	if err != nil {
		t.Fatal(err)
	}
	gateway.transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		upstream.ServeHTTP(recorder, request)
		return recorder.Result(), nil
	})
	request := httptest.NewRequest(http.MethodGet, "/api/user/getUserInfo", nil)
	request.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	request.Header.Set("X-User-Id", "999")
	response := httptest.NewRecorder()
	gateway.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
func TestGatewayWhitelistCORSAndEmptyDiscovery(t *testing.T) {
	gateway, _ := newTestGateway(t, "", context.DeadlineExceeded)
	public := httptest.NewRequest(http.MethodPost, "/api/user/auth/refresh", nil)
	public.Header.Set("Origin", "https://evil.example")
	response := httptest.NewRecorder()
	gateway.ServeHTTP(response, public)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unlisted origin status=%d", response.Code)
	}
	public = httptest.NewRequest(http.MethodPost, "/api/user/auth/refresh", nil)
	public.Header.Set("Origin", "https://relayim.example")
	response = httptest.NewRecorder()
	gateway.ServeHTTP(response, public)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty discovery status=%d", response.Code)
	}
	if response.Header().Get("Access-Control-Allow-Origin") != "https://relayim.example" {
		t.Fatal("allowed CORS origin missing")
	}
}
