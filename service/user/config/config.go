package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/common/verification"
	"github.com/jiawei-wang-dev/relayim-go/service/user/storage"
)

type Config struct {
	ListenAddr, AdvertiseAddr, MySQLDSN, RedisAddr, RedisPassword, RedisNamespace string
	RedisDB                                                                       int
	EtcdEndpoints                                                                 []string
	JWT                                                                           auth.TokenConfig
	IdentitySecret                                                                string
	Password                                                                      auth.PasswordPolicy
	Verification                                                                  verification.Config
	VerificationWebhookURL, VerificationWebhookToken                              string
	Environment, VerificationDeliveryFile                                         string
	Snowflake                                                                     idgen.Config
	MinIO                                                                         storage.Config
	ShutdownTimeout                                                               time.Duration
	LoginFailureLimit                                                             int
	LoginFailureWindow                                                            time.Duration
}

func Load() (Config, error) {
	if err := validateEnvironmentSyntax(); err != nil {
		return Config{}, err
	}
	c := Config{ListenAddr: env("RELAYIM_USER_LISTEN_ADDR", "127.0.0.1:8081"), AdvertiseAddr: os.Getenv("RELAYIM_USER_ADVERTISE_ADDR"), MySQLDSN: os.Getenv("RELAYIM_MYSQL_DSN"), RedisAddr: os.Getenv("RELAYIM_REDIS_ADDR"), RedisPassword: os.Getenv("RELAYIM_REDIS_PASSWORD"), RedisNamespace: env("RELAYIM_REDIS_NAMESPACE", "relayim"), RedisDB: envInt("RELAYIM_REDIS_DB", 0), EtcdEndpoints: split(os.Getenv("RELAYIM_ETCD_ENDPOINTS")), IdentitySecret: os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), VerificationWebhookURL: os.Getenv("RELAYIM_VERIFICATION_WEBHOOK_URL"), VerificationWebhookToken: os.Getenv("RELAYIM_VERIFICATION_WEBHOOK_TOKEN"), Environment: env("RELAYIM_ENVIRONMENT", "production"), VerificationDeliveryFile: os.Getenv("RELAYIM_TEST_VERIFICATION_FILE"), ShutdownTimeout: envDuration("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second), LoginFailureLimit: envInt("RELAYIM_LOGIN_FAILURE_LIMIT", 5), LoginFailureWindow: envDuration("RELAYIM_LOGIN_FAILURE_WINDOW", 15*time.Minute)}
	c.JWT = auth.TokenConfig{Issuer: env("RELAYIM_JWT_ISSUER", "relayim"), Audience: env("RELAYIM_JWT_AUDIENCE", "relayim-clients"), SigningKey: os.Getenv("RELAYIM_JWT_SIGNING_KEY"), AccessTTL: envDuration("RELAYIM_ACCESS_TOKEN_TTL", 15*time.Minute), RefreshTTL: envDuration("RELAYIM_REFRESH_TOKEN_TTL", 720*time.Hour), ClockSkew: envDuration("RELAYIM_JWT_CLOCK_SKEW", 30*time.Second), TokenPrefix: "Bearer", TokenSource: "header", SingleLogin: envBool("RELAYIM_SINGLE_LOGIN", true)}
	c.Password = auth.PasswordPolicy{MinLength: envInt("RELAYIM_PASSWORD_MIN_LENGTH", 8), MaxLength: envInt("RELAYIM_PASSWORD_MAX_LENGTH", 72), BcryptCost: envInt("RELAYIM_BCRYPT_COST", 12)}
	c.Verification = verification.Config{TTL: envDuration("RELAYIM_VERIFICATION_TTL", 5*time.Minute), SendInterval: envDuration("RELAYIM_VERIFICATION_SEND_INTERVAL", time.Minute), MaxAttempts: envInt("RELAYIM_VERIFICATION_MAX_ATTEMPTS", 5), HashPepper: os.Getenv("RELAYIM_VERIFICATION_PEPPER")}
	c.Snowflake = idgen.Config{WorkerID: int64(envInt("RELAYIM_SNOWFLAKE_WORKER_ID", 0)), DataCenterID: int64(envInt("RELAYIM_SNOWFLAKE_DATACENTER_ID", 0))}
	c.MinIO = storage.Config{Endpoint: os.Getenv("RELAYIM_MINIO_ENDPOINT"), AccessKey: os.Getenv("RELAYIM_MINIO_ACCESS_KEY"), SecretKey: os.Getenv("RELAYIM_MINIO_SECRET_KEY"), Secure: envBool("RELAYIM_MINIO_SECURE", false), Bucket: env("RELAYIM_MINIO_BUCKET", "relayim"), PublicURL: os.Getenv("RELAYIM_MINIO_PUBLIC_URL"), PresignTTL: envDuration("RELAYIM_MINIO_PRESIGN_TTL", 5*time.Minute), MaxBytes: int64(envInt("RELAYIM_AVATAR_MAX_BYTES", 5*1024*1024)), AllowedExtensions: split(env("RELAYIM_AVATAR_EXTENSIONS", ".jpg,.jpeg,.png,.webp"))}
	if c.AdvertiseAddr == "" {
		c.AdvertiseAddr = c.ListenAddr
	}
	return c, c.Validate()
}
func validateEnvironmentSyntax() error {
	for _, name := range []string{"RELAYIM_REDIS_DB", "RELAYIM_PASSWORD_MIN_LENGTH", "RELAYIM_PASSWORD_MAX_LENGTH", "RELAYIM_BCRYPT_COST", "RELAYIM_VERIFICATION_MAX_ATTEMPTS", "RELAYIM_SNOWFLAKE_WORKER_ID", "RELAYIM_SNOWFLAKE_DATACENTER_ID", "RELAYIM_AVATAR_MAX_BYTES", "RELAYIM_LOGIN_FAILURE_LIMIT"} {
		if raw := os.Getenv(name); raw != "" {
			if _, err := strconv.Atoi(raw); err != nil {
				return fmt.Errorf("%s must be an integer", name)
			}
		}
	}
	for _, name := range []string{"RELAYIM_SINGLE_LOGIN", "RELAYIM_MINIO_SECURE"} {
		if raw := os.Getenv(name); raw != "" {
			if _, err := strconv.ParseBool(raw); err != nil {
				return fmt.Errorf("%s must be a boolean", name)
			}
		}
	}
	for _, name := range []string{"RELAYIM_SHUTDOWN_TIMEOUT", "RELAYIM_ACCESS_TOKEN_TTL", "RELAYIM_REFRESH_TOKEN_TTL", "RELAYIM_JWT_CLOCK_SKEW", "RELAYIM_VERIFICATION_TTL", "RELAYIM_VERIFICATION_SEND_INTERVAL", "RELAYIM_MINIO_PRESIGN_TTL", "RELAYIM_LOGIN_FAILURE_WINDOW"} {
		if raw := os.Getenv(name); raw != "" {
			if _, err := time.ParseDuration(raw); err != nil {
				return fmt.Errorf("%s must be a Go duration", name)
			}
		}
	}
	return nil
}
func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("user listen address: %w", err)
	}
	if c.MySQLDSN == "" || c.RedisAddr == "" || len(c.EtcdEndpoints) == 0 {
		return errors.New("MySQL, Redis, and etcd configuration is required")
	}
	if err := c.JWT.Validate(); err != nil {
		return err
	}
	if len(c.IdentitySecret) < 32 {
		return errors.New("internal identity secret must contain at least 32 bytes")
	}
	if err := c.Password.Validate(); err != nil {
		return err
	}
	if err := c.Verification.Validate(); err != nil {
		return err
	}
	if err := c.Snowflake.Validate(); err != nil {
		return err
	}
	if err := c.MinIO.Validate(); err != nil {
		return err
	}
	if c.ShutdownTimeout <= 0 {
		return errors.New("shutdown timeout must be positive")
	}
	if c.LoginFailureLimit < 1 || c.LoginFailureLimit > 100 || c.LoginFailureWindow < time.Minute || c.LoginFailureWindow > 24*time.Hour {
		return errors.New("login failure limit configuration is invalid")
	}
	if c.Environment == "test" {
		if !filepath.IsAbs(c.VerificationDeliveryFile) {
			return errors.New("test verification file must be absolute")
		}
	} else if c.VerificationWebhookURL == "" || c.VerificationWebhookToken == "" {
		return errors.New("verification webhook configuration is required outside test")
	}
	return nil
}
func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func split(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if value = strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}
func envInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
func envBool(name string, fallback bool) bool {
	value, err := strconv.ParseBool(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
func envDuration(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
