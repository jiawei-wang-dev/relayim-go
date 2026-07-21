package message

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
	ListenAddr, MySQLDSN, RedisAddr, RedisPassword, RedisNamespace string
	RedisDB                                                        int
	KafkaBrokers                                                   []string
	UserRPCAddr                                                    string
	Snowflake                                                      idgen.Config
	MaxGroupMembers, KafkaMaxBytes                                 int
	ConsumeMinBackoff, ConsumeMaxBackoff, ShutdownTimeout          time.Duration
}

func LoadConfig() (Config, error) {
	workerID, err := requiredInt("RELAYIM_MESSAGE_WORKER_SNOWFLAKE_WORKER_ID")
	if err != nil {
		return Config{}, err
	}
	datacenterID, err := requiredInt("RELAYIM_MESSAGE_WORKER_SNOWFLAKE_DATACENTER_ID")
	if err != nil {
		return Config{}, err
	}
	config := Config{
		ListenAddr:        env("RELAYIM_MESSAGE_WORKER_LISTEN_ADDR", "127.0.0.1:8084"),
		MySQLDSN:          strings.TrimSpace(os.Getenv("RELAYIM_MYSQL_DSN")),
		RedisAddr:         strings.TrimSpace(os.Getenv("RELAYIM_REDIS_ADDR")),
		RedisPassword:     os.Getenv("RELAYIM_REDIS_PASSWORD"),
		RedisNamespace:    env("RELAYIM_REDIS_NAMESPACE", "relayim"),
		RedisDB:           optionalInt("RELAYIM_REDIS_DB", 0),
		KafkaBrokers:      list(os.Getenv("RELAYIM_KAFKA_BROKERS")),
		UserRPCAddr:       strings.TrimSpace(os.Getenv("RELAYIM_USER_RPC_ADDR")),
		Snowflake:         idgen.Config{WorkerID: int64(workerID), DataCenterID: int64(datacenterID)},
		MaxGroupMembers:   optionalInt("RELAYIM_MESSAGE_MAX_GROUP_MEMBERS", 5000),
		KafkaMaxBytes:     optionalInt("RELAYIM_MESSAGE_KAFKA_MAX_BYTES", 1<<20),
		ConsumeMinBackoff: optionalDuration("RELAYIM_MESSAGE_CONSUME_MIN_BACKOFF", 100*time.Millisecond),
		ConsumeMaxBackoff: optionalDuration("RELAYIM_MESSAGE_CONSUME_MAX_BACKOFF", 5*time.Second),
		ShutdownTimeout:   optionalDuration("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second),
	}
	return config, config.Validate()
}

func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("message worker listen address: %w", err)
	}
	if _, _, err := net.SplitHostPort(c.UserRPCAddr); err != nil {
		return fmt.Errorf("message worker User RPC address: %w", err)
	}
	if c.MySQLDSN == "" || c.RedisAddr == "" || c.RedisNamespace == "" || len(c.KafkaBrokers) == 0 {
		return errors.New("message worker MySQL, Redis, and Kafka configuration is required")
	}
	if err := c.Snowflake.Validate(); err != nil {
		return err
	}
	if c.MaxGroupMembers < 1 || c.MaxGroupMembers > 100000 || c.KafkaMaxBytes < 65536 || c.KafkaMaxBytes > 16<<20 {
		return errors.New("message worker scale limits are invalid")
	}
	if c.ConsumeMinBackoff <= 0 || c.ConsumeMaxBackoff < c.ConsumeMinBackoff || c.ShutdownTimeout <= 0 {
		return errors.New("message worker lifecycle durations are invalid")
	}
	return nil
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func list(raw string) []string {
	var values []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			values = append(values, item)
		}
	}
	return values
}
func requiredInt(name string) (int, error) {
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
func optionalInt(name string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return fallback
	}
	return parsed
}
func optionalDuration(name string, fallback time.Duration) time.Duration {
	parsed, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return fallback
	}
	return parsed
}
