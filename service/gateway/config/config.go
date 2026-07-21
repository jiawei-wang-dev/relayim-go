package config

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/service/gateway"
)

type Config struct {
	ListenAddr, RedisAddr, RedisPassword, RedisNamespace string
	RedisDB                                              int
	EtcdEndpoints                                        []string
	JWT                                                  auth.TokenConfig
	IdentitySecret                                       string
	Gateway                                              gateway.Config
	ShutdownTimeout                                      time.Duration
}

func Load() (Config, error) {
	if err := validateEnvironmentSyntax(); err != nil {
		return Config{}, err
	}
	c := Config{ListenAddr: value("RELAYIM_GATEWAY_LISTEN_ADDR", "127.0.0.1:8080"), RedisAddr: os.Getenv("RELAYIM_REDIS_ADDR"), RedisPassword: os.Getenv("RELAYIM_REDIS_PASSWORD"), RedisNamespace: value("RELAYIM_REDIS_NAMESPACE", "relayim"), RedisDB: integer("RELAYIM_REDIS_DB", 0), EtcdEndpoints: list(os.Getenv("RELAYIM_ETCD_ENDPOINTS")), IdentitySecret: os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), ShutdownTimeout: duration("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second)}
	c.JWT = auth.TokenConfig{Issuer: value("RELAYIM_JWT_ISSUER", "relayim"), Audience: value("RELAYIM_JWT_AUDIENCE", "relayim-clients"), SigningKey: os.Getenv("RELAYIM_JWT_SIGNING_KEY"), AccessTTL: duration("RELAYIM_ACCESS_TOKEN_TTL", 15*time.Minute), RefreshTTL: duration("RELAYIM_REFRESH_TOKEN_TTL", 720*time.Hour), ClockSkew: duration("RELAYIM_JWT_CLOCK_SKEW", 30*time.Second), TokenPrefix: "Bearer", TokenSource: "header", SingleLogin: true}
	c.Gateway = gateway.Config{AllowedOrigins: list(os.Getenv("RELAYIM_CORS_ALLOWED_ORIGINS")), RequestTimeout: duration("RELAYIM_GATEWAY_REQUEST_TIMEOUT", 10*time.Second), DialTimeout: duration("RELAYIM_GATEWAY_DIAL_TIMEOUT", 3*time.Second), ResponseHeaderTimeout: duration("RELAYIM_GATEWAY_RESPONSE_HEADER_TIMEOUT", 8*time.Second), IdleConnTimeout: duration("RELAYIM_GATEWAY_IDLE_CONN_TIMEOUT", 90*time.Second), MaxIdleConns: integer("RELAYIM_GATEWAY_MAX_IDLE_CONNS", 100)}
	return c, c.Validate()
}
func validateEnvironmentSyntax() error {
	for _, name := range []string{"RELAYIM_REDIS_DB", "RELAYIM_GATEWAY_MAX_IDLE_CONNS"} {
		if raw := os.Getenv(name); raw != "" {
			if _, err := strconv.Atoi(raw); err != nil {
				return errors.New(name + " must be an integer")
			}
		}
	}
	for _, name := range []string{"RELAYIM_SHUTDOWN_TIMEOUT", "RELAYIM_ACCESS_TOKEN_TTL", "RELAYIM_REFRESH_TOKEN_TTL", "RELAYIM_JWT_CLOCK_SKEW", "RELAYIM_GATEWAY_REQUEST_TIMEOUT", "RELAYIM_GATEWAY_DIAL_TIMEOUT", "RELAYIM_GATEWAY_RESPONSE_HEADER_TIMEOUT", "RELAYIM_GATEWAY_IDLE_CONN_TIMEOUT"} {
		if raw := os.Getenv(name); raw != "" {
			if _, err := time.ParseDuration(raw); err != nil {
				return errors.New(name + " must be a Go duration")
			}
		}
	}
	return nil
}
func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return err
	}
	if c.RedisAddr == "" || len(c.EtcdEndpoints) == 0 {
		return errors.New("gateway Redis and etcd configuration is required")
	}
	if err := c.JWT.Validate(); err != nil {
		return err
	}
	if len(c.IdentitySecret) < 32 {
		return errors.New("internal identity secret must contain at least 32 bytes")
	}
	if err := c.Gateway.Validate(); err != nil {
		return err
	}
	if c.ShutdownTimeout <= 0 {
		return errors.New("shutdown timeout must be positive")
	}
	return nil
}
func value(name, fallback string) string {
	if result := strings.TrimSpace(os.Getenv(name)); result != "" {
		return result
	}
	return fallback
}
func list(raw string) []string {
	var result []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}
func integer(name string, fallback int) int {
	result, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return result
}
func duration(name string, fallback time.Duration) time.Duration {
	result, err := time.ParseDuration(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return result
}
