package redpacket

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
	ListenAddr, AdvertiseAddr, NodeID, MySQLDSN, RedisAddr, RedisPassword, RedisNamespace, IdentitySecret, UserRPCAddr                                                  string
	RedisDB                                                                                                                                                             int
	EtcdEndpoints, KafkaBrokers                                                                                                                                         []string
	KafkaMaxBytes                                                                                                                                                       int
	Snowflake                                                                                                                                                           idgen.Config
	ValidFor, StateTTL, ClaimRetention, RunnerInterval, OutboxClaimTTL, ReadBlock, ClaimIdle, ExpirationInterval, ExpirationLockTTL, ProcessingTimeout, ShutdownTimeout time.Duration
	MaxRetries                                                                                                                                                          int
	RelayMaxDeliveries                                                                                                                                                  int64
	BatchSize                                                                                                                                                           int64
}

func LoadConfig() (Config, error) {
	worker, err := requiredConfigInt("RELAYIM_REDPACKET_SNOWFLAKE_WORKER_ID")
	if err != nil {
		return Config{}, err
	}
	datacenter, err := requiredConfigInt("RELAYIM_REDPACKET_SNOWFLAKE_DATACENTER_ID")
	if err != nil {
		return Config{}, err
	}
	config := Config{ListenAddr: configValue("RELAYIM_REDPACKET_LISTEN_ADDR", "127.0.0.1:8086"), AdvertiseAddr: strings.TrimSpace(os.Getenv("RELAYIM_REDPACKET_ADVERTISE_ADDR")), NodeID: strings.TrimSpace(os.Getenv("RELAYIM_REDPACKET_NODE_ID")), MySQLDSN: strings.TrimSpace(os.Getenv("RELAYIM_MYSQL_DSN")), RedisAddr: strings.TrimSpace(os.Getenv("RELAYIM_REDIS_ADDR")), RedisPassword: os.Getenv("RELAYIM_REDIS_PASSWORD"), RedisNamespace: configValue("RELAYIM_REDIS_NAMESPACE", "relayim"), RedisDB: configInt("RELAYIM_REDIS_DB", 0), IdentitySecret: os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), UserRPCAddr: strings.TrimSpace(os.Getenv("RELAYIM_USER_RPC_ADDR")), EtcdEndpoints: configList("RELAYIM_ETCD_ENDPOINTS"), KafkaBrokers: configList("RELAYIM_KAFKA_BROKERS"), KafkaMaxBytes: configInt("RELAYIM_REDPACKET_KAFKA_MAX_BYTES", 1<<20), Snowflake: idgen.Config{WorkerID: int64(worker), DataCenterID: int64(datacenter)}, ValidFor: configDuration("RELAYIM_REDPACKET_VALID_FOR", 24*time.Hour), StateTTL: configDuration("RELAYIM_REDPACKET_STATE_TTL", 48*time.Hour), ClaimRetention: configDuration("RELAYIM_REDPACKET_CLAIM_RETENTION", 24*time.Hour), RunnerInterval: configDuration("RELAYIM_REDPACKET_RUNNER_INTERVAL", 200*time.Millisecond), OutboxClaimTTL: configDuration("RELAYIM_REDPACKET_OUTBOX_CLAIM_TTL", 10*time.Second), ReadBlock: configDuration("RELAYIM_REDPACKET_STREAM_READ_BLOCK", time.Second), ClaimIdle: configDuration("RELAYIM_REDPACKET_STREAM_CLAIM_IDLE", 10*time.Second), ExpirationInterval: configDuration("RELAYIM_REDPACKET_EXPIRATION_INTERVAL", time.Second), ExpirationLockTTL: configDuration("RELAYIM_REDPACKET_EXPIRATION_LOCK_TTL", 5*time.Second), ProcessingTimeout: configDuration("RELAYIM_REDPACKET_PROCESSING_TIMEOUT", 30*time.Second), ShutdownTimeout: configDuration("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second), MaxRetries: configInt("RELAYIM_REDPACKET_MAX_RETRIES", 20), RelayMaxDeliveries: int64(configInt("RELAYIM_REDPACKET_RELAY_MAX_DELIVERIES", 20)), BatchSize: int64(configInt("RELAYIM_REDPACKET_BATCH_SIZE", 100))}
	if config.AdvertiseAddr == "" {
		config.AdvertiseAddr = config.ListenAddr
	}
	return config, config.Validate()
}
func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return err
	}
	if _, _, err := net.SplitHostPort(c.AdvertiseAddr); err != nil {
		return err
	}
	if _, _, err := net.SplitHostPort(c.UserRPCAddr); err != nil {
		return err
	}
	if c.NodeID == "" || c.MySQLDSN == "" || c.RedisAddr == "" || c.RedisNamespace == "" || len(c.IdentitySecret) < 32 || len(c.EtcdEndpoints) == 0 || len(c.KafkaBrokers) == 0 {
		return errors.New("red packet required configuration is missing")
	}
	if err := c.Snowflake.Validate(); err != nil {
		return err
	}
	if c.ValidFor <= 0 || c.StateTTL <= c.ValidFor+c.ProcessingTimeout || c.ClaimRetention <= 0 || c.RunnerInterval <= 0 || c.OutboxClaimTTL <= c.RunnerInterval || c.ReadBlock <= 0 || c.ClaimIdle <= c.ReadBlock || c.ExpirationInterval <= 0 || c.ExpirationLockTTL <= c.ExpirationInterval || c.ProcessingTimeout <= c.ExpirationLockTTL || c.ShutdownTimeout <= 0 || c.MaxRetries < 1 || c.RelayMaxDeliveries < 1 || c.BatchSize < 1 || c.BatchSize > 500 {
		return errors.New("red packet lifecycle configuration is invalid")
	}
	return nil
}
func configValue(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func configInt(name string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return fallback
	}
	return value
}
func requiredConfigInt(name string) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	result, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	return result, nil
}
func configList(name string) []string {
	var result []string
	for _, item := range strings.Split(os.Getenv(name), ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}
func configDuration(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return fallback
	}
	return value
}
