package offline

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
	ListenAddr, AdvertiseAddr, MySQLDSN, RedisAddr, RedisPassword, RedisNamespace, IdentitySecret string
	RedisDB                                                                                       int
	EtcdEndpoints, KafkaBrokers                                                                   []string
	KafkaMaxBytes                                                                                 int
	ConsumeMinBackoff, ConsumeMaxBackoff, ShutdownTimeout, HotCacheTTL                            time.Duration
	Snowflake                                                                                     idgen.Config
	Canal                                                                                         CanalConfig
}

func LoadConfig() (Config, error) {
	worker, err := requiredEnvInt("RELAYIM_OFFLINE_SNOWFLAKE_WORKER_ID")
	if err != nil {
		return Config{}, err
	}
	datacenter, err := requiredEnvInt("RELAYIM_OFFLINE_SNOWFLAKE_DATACENTER_ID")
	if err != nil {
		return Config{}, err
	}
	canalPort := envInt("RELAYIM_CANAL_PORT", 11111)
	config := Config{ListenAddr: envValue("RELAYIM_OFFLINE_LISTEN_ADDR", "127.0.0.1:8085"), AdvertiseAddr: strings.TrimSpace(os.Getenv("RELAYIM_OFFLINE_ADVERTISE_ADDR")), MySQLDSN: strings.TrimSpace(os.Getenv("RELAYIM_MYSQL_DSN")), RedisAddr: strings.TrimSpace(os.Getenv("RELAYIM_REDIS_ADDR")), RedisPassword: os.Getenv("RELAYIM_REDIS_PASSWORD"), RedisNamespace: envValue("RELAYIM_REDIS_NAMESPACE", "relayim"), RedisDB: envInt("RELAYIM_REDIS_DB", 0), IdentitySecret: os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), EtcdEndpoints: envList("RELAYIM_ETCD_ENDPOINTS"), KafkaBrokers: envList("RELAYIM_KAFKA_BROKERS"), KafkaMaxBytes: envInt("RELAYIM_OFFLINE_KAFKA_MAX_BYTES", 1<<20), ConsumeMinBackoff: envDuration("RELAYIM_OFFLINE_CONSUME_MIN_BACKOFF", 100*time.Millisecond), ConsumeMaxBackoff: envDuration("RELAYIM_OFFLINE_CONSUME_MAX_BACKOFF", 5*time.Second), ShutdownTimeout: envDuration("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second), HotCacheTTL: envDuration("RELAYIM_OFFLINE_HOT_CACHE_TTL", 8*24*time.Hour), Snowflake: idgen.Config{WorkerID: int64(worker), DataCenterID: int64(datacenter)}, Canal: CanalConfig{Address: strings.TrimSpace(os.Getenv("RELAYIM_CANAL_ADDR")), Port: canalPort, Username: os.Getenv("RELAYIM_CANAL_USERNAME"), Password: os.Getenv("RELAYIM_CANAL_PASSWORD"), Destination: envValue("RELAYIM_CANAL_DESTINATION", "relayim"), Schema: envValue("RELAYIM_CANAL_SCHEMA", "relayim"), Table: "message", SocketTimeout: envDuration("RELAYIM_CANAL_SOCKET_TIMEOUT", 5*time.Second), IdleTimeout: envDuration("RELAYIM_CANAL_IDLE_TIMEOUT", 30*time.Second), MinBackoff: envDuration("RELAYIM_CANAL_MIN_BACKOFF", 200*time.Millisecond), MaxBackoff: envDuration("RELAYIM_CANAL_MAX_BACKOFF", 5*time.Second), BatchSize: int32(envInt("RELAYIM_CANAL_BATCH_SIZE", 100))}}
	if config.AdvertiseAddr == "" {
		config.AdvertiseAddr = config.ListenAddr
	}
	return config, config.Validate()
}
func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("offline listen address: %w", err)
	}
	if _, _, err := net.SplitHostPort(c.AdvertiseAddr); err != nil {
		return fmt.Errorf("offline advertise address: %w", err)
	}
	if c.MySQLDSN == "" || c.RedisAddr == "" || c.RedisNamespace == "" || len(c.EtcdEndpoints) == 0 || len(c.KafkaBrokers) == 0 || len(c.IdentitySecret) < 32 {
		return errors.New("offline MySQL, Redis, etcd, Kafka, and identity configuration is required")
	}
	if c.KafkaMaxBytes < 65536 || c.KafkaMaxBytes > 16<<20 || c.ConsumeMinBackoff <= 0 || c.ConsumeMaxBackoff < c.ConsumeMinBackoff || c.ShutdownTimeout <= 0 || c.HotCacheTTL < HotRetention {
		return errors.New("offline lifecycle or scale configuration is invalid")
	}
	if err := c.Snowflake.Validate(); err != nil {
		return err
	}
	return c.Canal.Validate()
}
func envValue(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func envInt(name string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return fallback
	}
	return value
}
func requiredEnvInt(name string) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	return parsed, nil
}
func envList(name string) []string {
	var result []string
	for _, value := range strings.Split(os.Getenv(name), ",") {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}
func envDuration(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return fallback
	}
	return value
}
