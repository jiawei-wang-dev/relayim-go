package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderUserID    = "X-RelayIM-User-Id"
	HeaderSessionID = "X-RelayIM-Session-Id"
	HeaderTimestamp = "X-RelayIM-Identity-Timestamp"
	HeaderSignature = "X-RelayIM-Identity-Signature"
)

var spoofableHeaders = []string{"X-User-Id", "X-Session-Id", "X-Authenticated-User", HeaderUserID, HeaderSessionID, HeaderTimestamp, HeaderSignature}

type Identity struct {
	UserID    int64
	SessionID string
}
type identityKey struct{}

func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}
func GetIdentity(ctx context.Context) (Identity, error) {
	identity, ok := ctx.Value(identityKey{}).(Identity)
	if !ok || identity.UserID <= 0 || identity.SessionID == "" {
		return Identity{}, errors.New("trusted identity is missing")
	}
	return identity, nil
}

type IdentitySigner struct {
	secret []byte
	maxAge time.Duration
	now    func() time.Time
}

func NewIdentitySigner(secret string, maxAge time.Duration) (*IdentitySigner, error) {
	if len(secret) < 32 {
		return nil, errors.New("internal identity signing secret must contain at least 32 bytes")
	}
	if maxAge <= 0 || maxAge > 5*time.Minute {
		return nil, errors.New("internal identity maximum age must be between zero and five minutes")
	}
	return &IdentitySigner{secret: []byte(secret), maxAge: maxAge, now: time.Now}, nil
}

func StripIdentityHeaders(header http.Header) {
	for _, name := range spoofableHeaders {
		header.Del(name)
	}
}

func (s *IdentitySigner) Inject(request *http.Request, identity Identity) error {
	if request == nil || identity.UserID <= 0 || identity.SessionID == "" {
		return errors.New("cannot inject invalid identity")
	}
	StripIdentityHeaders(request.Header)
	timestamp := strconv.FormatInt(s.now().UTC().Unix(), 10)
	user := strconv.FormatInt(identity.UserID, 10)
	signature := s.sign(request.Method, request.URL.EscapedPath(), user, identity.SessionID, timestamp)
	request.Header.Set(HeaderUserID, user)
	request.Header.Set(HeaderSessionID, identity.SessionID)
	request.Header.Set(HeaderTimestamp, timestamp)
	request.Header.Set(HeaderSignature, signature)
	request.Header.Set("X-User-Id", user)
	request.Header.Set("X-Session-Id", identity.SessionID)
	request.Header.Set("X-Authenticated-User", user)
	return nil
}

func (s *IdentitySigner) Verify(request *http.Request) (Identity, error) {
	if request == nil {
		return Identity{}, errors.New("identity request is nil")
	}
	user, session, timestamp, signature := request.Header.Get(HeaderUserID), request.Header.Get(HeaderSessionID), request.Header.Get(HeaderTimestamp), request.Header.Get(HeaderSignature)
	unix, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return Identity{}, errors.New("identity timestamp is invalid")
	}
	age := s.now().UTC().Sub(time.Unix(unix, 0).UTC())
	if age < -s.maxAge || age > s.maxAge {
		return Identity{}, errors.New("identity signature is stale")
	}
	expected := s.sign(request.Method, request.URL.EscapedPath(), user, session, timestamp)
	decoded, err := hex.DecodeString(signature)
	if err != nil || !hmac.Equal(decoded, mustDecodeHex(expected)) {
		return Identity{}, errors.New("identity signature is invalid")
	}
	userID, err := strconv.ParseInt(user, 10, 64)
	if err != nil || userID <= 0 || strings.ContainsAny(session, "\r\n") || session == "" {
		return Identity{}, errors.New("identity values are invalid")
	}
	return Identity{UserID: userID, SessionID: session}, nil
}

func (s *IdentitySigner) sign(method, path, user, session, timestamp string) string {
	mac := hmac.New(sha256.New, s.secret)
	_, _ = fmt.Fprintf(mac, "%s\n%s\n%s\n%s\n%s", method, path, user, session, timestamp)
	return hex.EncodeToString(mac.Sum(nil))
}
func mustDecodeHex(value string) []byte { decoded, _ := hex.DecodeString(value); return decoded }
