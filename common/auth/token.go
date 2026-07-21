package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const AccessTokenType = "access"

type TokenConfig struct {
	Issuer      string
	Audience    string
	SigningKey  string
	AccessTTL   time.Duration
	RefreshTTL  time.Duration
	ClockSkew   time.Duration
	TokenPrefix string
	TokenSource string
	SingleLogin bool
}

func (c TokenConfig) Validate() error {
	if strings.TrimSpace(c.Issuer) == "" || strings.TrimSpace(c.Audience) == "" {
		return errors.New("JWT issuer and audience are required")
	}
	if len(c.SigningKey) < 32 {
		return errors.New("JWT signing key must contain at least 32 bytes")
	}
	if c.AccessTTL <= 0 || c.RefreshTTL <= c.AccessTTL {
		return errors.New("refresh token TTL must be greater than a positive access token TTL")
	}
	if c.ClockSkew < 0 || c.ClockSkew > time.Minute {
		return errors.New("JWT clock skew must be between zero and one minute")
	}
	if c.TokenPrefix != "Bearer" {
		return errors.New("only the Bearer token prefix is supported")
	}
	if c.TokenSource != "header" {
		return errors.New("only the Authorization header token source is supported")
	}
	return nil
}

type Claims struct {
	TokenType string `json:"token_type"`
	SessionID string `json:"session_id"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	AccessToken   string
	RefreshToken  string
	Session       Session
	AccessExpiry  time.Time
	RefreshExpiry time.Time
}

type Manager struct {
	config TokenConfig
	now    func() time.Time
}

func NewManager(config TokenConfig) (*Manager, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return &Manager{config: config, now: time.Now}, nil
}

func (m *Manager) Issue(userID int64) (TokenPair, error) {
	if userID <= 0 {
		return TokenPair{}, errors.New("token subject must be positive")
	}
	now := m.now().UTC()
	sessionID, err := randomValue(24)
	if err != nil {
		return TokenPair{}, err
	}
	return m.issue(userID, sessionID, now)
}

func (m *Manager) Rotate(userID int64, sessionID string) (TokenPair, error) {
	if userID <= 0 || sessionID == "" {
		return TokenPair{}, errors.New("token rotation identity is invalid")
	}
	return m.issue(userID, sessionID, m.now().UTC())
}

func (m *Manager) issue(userID int64, sessionID string, now time.Time) (TokenPair, error) {
	jti, err := randomValue(24)
	if err != nil {
		return TokenPair{}, fmt.Errorf("generate access token id: %w", err)
	}
	refresh, err := randomValue(32)
	if err != nil {
		return TokenPair{}, fmt.Errorf("generate refresh token: %w", err)
	}
	accessExpiry := now.Add(m.config.AccessTTL)
	refreshExpiry := now.Add(m.config.RefreshTTL)
	claims := Claims{
		TokenType: AccessTokenType,
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.config.Issuer,
			Subject:   strconv.FormatInt(userID, 10),
			Audience:  jwt.ClaimStrings{m.config.Audience},
			ExpiresAt: jwt.NewNumericDate(accessExpiry),
			NotBefore: jwt.NewNumericDate(now),
			IssuedAt:  jwt.NewNumericDate(now),
			ID:        jti,
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(m.config.SigningKey))
	if err != nil {
		return TokenPair{}, fmt.Errorf("sign access token: %w", err)
	}
	session := Session{UserID: userID, SessionID: sessionID, AccessJTI: jti, RefreshHash: HashRefreshToken(refresh)}
	return TokenPair{AccessToken: raw, RefreshToken: refresh, Session: session, AccessExpiry: accessExpiry, RefreshExpiry: refreshExpiry}, nil
}

func (m *Manager) ParseAccess(raw string) (Claims, error) {
	claims := Claims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(m.config.Issuer),
		jwt.WithAudience(m.config.Audience),
		jwt.WithLeeway(m.config.ClockSkew),
		jwt.WithIssuedAt(),
	)
	token, err := parser.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected JWT signing method")
		}
		return []byte(m.config.SigningKey), nil
	})
	if err != nil || !token.Valid {
		return Claims{}, errors.New("access token is invalid")
	}
	if claims.TokenType != AccessTokenType || claims.SessionID == "" || claims.ID == "" || claims.Subject == "" {
		return Claims{}, errors.New("access token claims are invalid")
	}
	if _, err := strconv.ParseInt(claims.Subject, 10, 64); err != nil {
		return Claims{}, errors.New("access token subject is invalid")
	}
	return claims, nil
}

func HashRefreshToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func randomValue(size int) (string, error) {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
