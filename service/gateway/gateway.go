package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/common/discovery"
)

type Resolver interface {
	Next() (discovery.Node, error)
	Ready() bool
}
type UnavailableResolver struct{}

func (UnavailableResolver) Next() (discovery.Node, error) {
	return discovery.Node{}, errors.New("service is not implemented in this phase")
}
func (UnavailableResolver) Ready() bool { return true }

type Route struct {
	Prefix   string
	Resolver Resolver
}
type Config struct {
	AllowedOrigins        []string
	RequestTimeout        time.Duration
	DialTimeout           time.Duration
	ResponseHeaderTimeout time.Duration
	IdleConnTimeout       time.Duration
	MaxIdleConns          int
}

func (c Config) Validate() error {
	if len(c.AllowedOrigins) == 0 {
		return errors.New("gateway allowed origins must not be empty")
	}
	for _, origin := range c.AllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme == "" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("gateway allowed origin %q is invalid", origin)
		}
	}
	if c.RequestTimeout <= 0 || c.DialTimeout <= 0 || c.ResponseHeaderTimeout <= 0 || c.IdleConnTimeout <= 0 || c.MaxIdleConns < 1 {
		return errors.New("gateway transport timeouts and pool size must be positive")
	}
	return nil
}

type Gateway struct {
	tokens    *auth.Manager
	sessions  auth.SessionStore
	signer    *auth.IdentitySigner
	routes    []Route
	origins   map[string]struct{}
	timeout   time.Duration
	transport http.RoundTripper
}

func New(config Config, tokens *auth.Manager, sessions auth.SessionStore, signer *auth.IdentitySigner, routes []Route) (*Gateway, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if tokens == nil || sessions == nil || signer == nil {
		return nil, errors.New("gateway authentication dependencies are required")
	}
	if len(routes) == 0 {
		return nil, errors.New("gateway routes must not be empty")
	}
	for _, route := range routes {
		if !strings.HasPrefix(route.Prefix, "/") || route.Resolver == nil {
			return nil, errors.New("gateway route is invalid")
		}
	}
	origins := map[string]struct{}{}
	for _, origin := range config.AllowedOrigins {
		origins[origin] = struct{}{}
	}
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: config.DialTimeout, KeepAlive: 30 * time.Second}).DialContext, ForceAttemptHTTP2: true, MaxIdleConns: config.MaxIdleConns, MaxIdleConnsPerHost: config.MaxIdleConns, IdleConnTimeout: config.IdleConnTimeout, TLSHandshakeTimeout: config.DialTimeout, ResponseHeaderTimeout: config.ResponseHeaderTimeout, ExpectContinueTimeout: time.Second}
	return &Gateway{tokens: tokens, sessions: sessions, signer: signer, routes: routes, origins: origins, timeout: config.RequestTimeout, transport: transport}, nil
}

func (g *Gateway) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Path == "/healthz" {
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if request.URL.Path == "/readyz" {
		for _, route := range g.routes {
			if !route.Resolver.Ready() {
				writeFailure(writer, http.StatusServiceUnavailable, appcommon.NewError(appcommon.DependencyError))
				return
			}
		}
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ready"})
		return
	}
	if !g.cors(writer, request) {
		return
	}
	route, ok := g.match(request.URL.Path)
	if !ok {
		writeFailure(writer, http.StatusNotFound, appcommon.NewError(appcommon.NotFoundError))
		return
	}
	auth.StripIdentityHeaders(request.Header)
	if !isPublic(request.Method, request.URL.Path) {
		identity, err := g.authenticate(request)
		if err != nil {
			writeFailure(writer, http.StatusUnauthorized, appcommon.NewError(appcommon.InvalidToken))
			return
		}
		if err = g.signer.Inject(request, identity); err != nil {
			writeFailure(writer, http.StatusInternalServerError, appcommon.WrapError(appcommon.SystemError, err))
			return
		}
	}
	if strings.HasPrefix(request.URL.Path, "/api/user/chat/") {
		// Only the signed internal identity is needed downstream.
		request.Header.Del("Authorization")
		request.Header.Del("Cookie")
		correlation := rand.Text()
		request.Header.Set(chatmsg.RequestHeader, correlation)
		writer.Header().Set(chatmsg.RequestHeader, correlation)
	}
	timeout := g.timeout
	if request.URL.Path == "/api/user/chat/upload" && request.Method == http.MethodPost {
		timeout = chatmsg.UploadTimeout
	}
	ctx, cancel := context.WithTimeout(request.Context(), timeout)
	defer cancel()
	request = request.WithContext(ctx)
	node, err := route.Resolver.Next()
	if err != nil {
		writeFailure(writer, http.StatusServiceUnavailable, appcommon.NewError(appcommon.DependencyError))
		return
	}
	target, err := parseTarget(node.Address)
	if err != nil {
		writeFailure(writer, http.StatusBadGateway, appcommon.NewError(appcommon.DependencyError))
		return
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	original := proxy.Director
	proxy.Director = func(out *http.Request) { original(out); out.Host = target.Host }
	proxy.Transport = g.transport
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		writeFailure(w, http.StatusBadGateway, appcommon.NewError(appcommon.DependencyError))
	}
	proxy.ServeHTTP(writer, request)
}
func (g *Gateway) Close() {
	if transport, ok := g.transport.(interface{ CloseIdleConnections() }); ok {
		transport.CloseIdleConnections()
	}
}

func (g *Gateway) authenticate(request *http.Request) (auth.Identity, error) {
	value := strings.TrimSpace(request.Header.Get("Authorization"))
	parts := strings.Fields(value)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return auth.Identity{}, errors.New("Bearer access token is required")
	}
	claims, err := g.tokens.ParseAccess(parts[1])
	if err != nil {
		return auth.Identity{}, err
	}
	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return auth.Identity{}, err
	}
	session, err := g.sessions.FindAccess(request.Context(), claims.ID)
	if err != nil || session.UserID != userID || session.SessionID != claims.SessionID || session.AccessJTI != claims.ID {
		return auth.Identity{}, auth.ErrSessionNotFound
	}
	return auth.Identity{UserID: userID, SessionID: claims.SessionID}, nil
}
func (g *Gateway) match(path string) (Route, bool) {
	for _, route := range g.routes {
		if path == route.Prefix || strings.HasPrefix(path, strings.TrimRight(route.Prefix, "/")+"/") {
			return route, true
		}
	}
	return Route{}, false
}
func (g *Gateway) cors(writer http.ResponseWriter, request *http.Request) bool {
	origin := request.Header.Get("Origin")
	if origin != "" {
		if _, ok := g.origins[origin]; !ok {
			writeFailure(writer, http.StatusForbidden, appcommon.NewError(appcommon.ForbiddenError))
			return false
		}
		writer.Header().Set("Access-Control-Allow-Origin", origin)
		writer.Header().Set("Vary", "Origin")
		writer.Header().Set("Access-Control-Allow-Credentials", "true")
	}
	if request.Method == http.MethodOptions {
		writer.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		writer.Header().Set("Access-Control-Allow-Headers", "Authorization,Content-Type")
		writer.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

var publicRoutes = map[string]struct{}{"GET /api/user/sendCaptcha": {}, "POST /api/user/loginPassword": {}, "POST /api/user/loginCode": {}, "POST /api/user/register": {}, "POST /api/user/auth/refresh": {}}

func isPublic(method, path string) bool { _, ok := publicRoutes[method+" "+path]; return ok }
func parseTarget(address string) (*url.URL, error) {
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	target, err := url.Parse(address)
	if err != nil || target.Host == "" || target.User != nil {
		return nil, errors.New("invalid upstream address")
	}
	return target, nil
}
func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
func writeFailure(writer http.ResponseWriter, status int, err error) {
	writeJSON(writer, status, appcommon.Failure(err))
}
