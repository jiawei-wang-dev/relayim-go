package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
)

type Config struct {
	ListenAddr                                                            string
	MetricsAddr                                                           string
	AdvertiseAddr                                                         string
	MySQLDSN                                                              string
	RedisAddr                                                             string
	RedisPassword                                                         string
	RedisNamespace                                                        string
	RedisDB                                                               int
	EtcdEndpoints                                                         []string
	Snowflake                                                             idgen.Config
	ShutdownTimeout                                                       time.Duration
	IdentityCleanupInterval, IdentityStatsInterval, IdentityCleanupBudget time.Duration
	IdentityCleanupBatch, IdentityCleanupBatches                          int
}

func Load() (Config, error) {
	worker, err := requiredInt("RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID")
	if err != nil {
		return Config{}, err
	}
	datacenter, err := requiredInt("RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID")
	if err != nil {
		return Config{}, err
	}
	c := Config{
		ListenAddr:              env("RELAYIM_USER_RPC_LISTEN_ADDR", "127.0.0.1:8082"),
		MetricsAddr:             env("RELAYIM_USER_RPC_METRICS_ADDR", "127.0.0.1:9091"),
		AdvertiseAddr:           os.Getenv("RELAYIM_USER_RPC_ADVERTISE_ADDR"),
		MySQLDSN:                os.Getenv("RELAYIM_MYSQL_DSN"),
		RedisAddr:               os.Getenv("RELAYIM_REDIS_ADDR"),
		RedisPassword:           os.Getenv("RELAYIM_REDIS_PASSWORD"),
		RedisNamespace:          env("RELAYIM_REDIS_NAMESPACE", "relayim"),
		RedisDB:                 optionalInt("RELAYIM_REDIS_DB", 0),
		EtcdEndpoints:           split(os.Getenv("RELAYIM_ETCD_ENDPOINTS")),
		Snowflake:               idgen.Config{WorkerID: int64(worker), DataCenterID: int64(datacenter)},
		ShutdownTimeout:         optionalDuration("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second),
		IdentityCleanupInterval: optionalDuration("RELAYIM_IDENTITY_CLEANUP_INTERVAL", 5*time.Second),
		IdentityStatsInterval:   optionalDuration("RELAYIM_IDENTITY_STATS_INTERVAL", 10*time.Minute),
		IdentityCleanupBudget:   optionalDuration("RELAYIM_IDENTITY_CLEANUP_BUDGET", 2*time.Second),
		IdentityCleanupBatch:    optionalInt("RELAYIM_IDENTITY_CLEANUP_BATCH", 500),
		IdentityCleanupBatches:  optionalInt("RELAYIM_IDENTITY_CLEANUP_BATCHES", 20),
	}
	if c.AdvertiseAddr == "" {
		c.AdvertiseAddr = c.ListenAddr
	}
	return c, c.Validate()
}

func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("user RPC listen address: %w", err)
	}
	if _, _, err := net.SplitHostPort(c.MetricsAddr); err != nil {
		return fmt.Errorf("user RPC metrics address: %w", err)
	}
	if _, _, err := net.SplitHostPort(c.AdvertiseAddr); err != nil {
		return fmt.Errorf("user RPC advertise address: %w", err)
	}
	if c.MySQLDSN == "" || c.RedisAddr == "" || len(c.EtcdEndpoints) == 0 {
		return errors.New("user RPC MySQL, Redis, and etcd configuration is required")
	}
	if strings.TrimSpace(c.RedisNamespace) == "" {
		return errors.New("user RPC Redis namespace is required")
	}
	if err := c.Snowflake.Validate(); err != nil {
		return err
	}
	if c.ShutdownTimeout <= 0 || c.ShutdownTimeout > time.Minute {
		return errors.New("user RPC shutdown timeout must be between zero and one minute")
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
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func requiredInt(name string) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	return value, nil
}

func optionalInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}

func optionalDuration(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
