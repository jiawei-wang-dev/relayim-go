package realtime

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
)

type Authenticator struct {
	tokens          *auth.Manager
	sessions        auth.SessionStore
	allowQueryToken bool
}

func NewAuthenticator(tokens *auth.Manager, sessions auth.SessionStore, allowQueryToken bool) (*Authenticator, error) {
	if tokens == nil || sessions == nil {
		return nil, errors.New("realtime authentication dependencies are required")
	}
	return &Authenticator{tokens: tokens, sessions: sessions, allowQueryToken: allowQueryToken}, nil
}

func (a *Authenticator) Authenticate(request *http.Request) (auth.Identity, error) {
	identity, _, err := a.AuthenticateConnection(request)
	return identity, err
}

// The validator is bound to the handshake identity, not client frame fields.
// Access-token rotation invalidates the old connection; reconnect with the new token.
func (a *Authenticator) AuthenticateConnection(request *http.Request) (auth.Identity, func(context.Context) error, error) {
	value := strings.TrimSpace(request.Header.Get("Authorization"))
	parts := strings.Fields(value)
	raw := ""
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		raw = parts[1]
	}
	if raw == "" && a.allowQueryToken {
		raw = strings.TrimSpace(request.URL.Query().Get("access_token"))
	}
	if raw == "" {
		return auth.Identity{}, nil, errors.New("access token is required")
	}
	claims, err := a.tokens.ParseAccess(raw)
	if err != nil {
		return auth.Identity{}, nil, err
	}
	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return auth.Identity{}, nil, errors.New("access token subject is invalid")
	}
	session, err := a.sessions.FindAccess(request.Context(), claims.ID)
	if err != nil || session.UserID != userID || session.SessionID != claims.SessionID || session.AccessJTI != claims.ID {
		return auth.Identity{}, nil, auth.ErrSessionNotFound
	}
	validate := func(ctx context.Context) error {
		if claims.ExpiresAt == nil || !time.Now().Before(claims.ExpiresAt.Time) {
			return auth.ErrSessionNotFound
		}
		current, err := a.sessions.FindAccess(ctx, claims.ID)
		if err != nil {
			return err
		}
		if current.UserID != userID || current.SessionID != claims.SessionID || current.AccessJTI != claims.ID {
			return auth.ErrSessionNotFound
		}
		return nil
	}
	return auth.Identity{UserID: userID, SessionID: claims.SessionID}, validate, nil
}
