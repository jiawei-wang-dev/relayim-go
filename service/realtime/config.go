package realtime

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
)

type Config struct {
	ListenAddr, AdvertiseAddr, PublicWSURL, NodeID                    string
	AllowedOrigins                                                    []string
	AllowQueryToken                                                   bool
	RedisAddr, RedisPassword, RedisNamespace                          string
	RedisDB                                                           int
	EtcdEndpoints                                                     []string
	UserRPCAddr                                                       string
	KafkaBrokers                                                      []string
	JWT                                                               auth.TokenConfig
	Snowflake                                                         idgen.Config
	SendQueueSize                                                     int
	MessageRate, ReceiptRate                                          int
	WriteWait, PongWait, PingPeriod, LeaseTTL, LeaseRenew, RPCTimeout time.Duration
	PublishTimeout, MessageDedupeTTL, PublishLockTTL                  time.Duration
	DeliveryReadBlock, DeliveryClaimIdle                              time.Duration
	DeliveryConsumerName                                              string
	DeliveryBatchSize, DeliveryMaxAttempts                            int64
	MaxMessageBytes                                                   int64
	ShutdownTimeout                                                   time.Duration
}

func LoadConfig() (Config, error) {
	worker, err := requiredInt("RELAYIM_REALTIME_SNOWFLAKE_WORKER_ID")
	if err != nil {
		return Config{}, err
	}
	datacenter, err := requiredInt("RELAYIM_REALTIME_SNOWFLAKE_DATACENTER_ID")
	if err != nil {
		return Config{}, err
	}
	c := Config{
		ListenAddr:           envValue("RELAYIM_REALTIME_LISTEN_ADDR", "127.0.0.1:8083"),
		AdvertiseAddr:        os.Getenv("RELAYIM_REALTIME_ADVERTISE_ADDR"),
		PublicWSURL:          os.Getenv("RELAYIM_REALTIME_PUBLIC_WS_URL"),
		NodeID:               os.Getenv("RELAYIM_REALTIME_NODE_ID"),
		AllowedOrigins:       splitValues(os.Getenv("RELAYIM_REALTIME_ALLOWED_ORIGINS")),
		AllowQueryToken:      optionalBool("RELAYIM_REALTIME_ALLOW_QUERY_TOKEN", false),
		RedisAddr:            os.Getenv("RELAYIM_REDIS_ADDR"),
		RedisPassword:        os.Getenv("RELAYIM_REDIS_PASSWORD"),
		RedisNamespace:       envValue("RELAYIM_REDIS_NAMESPACE", "relayim"),
		RedisDB:              optionalIntValue("RELAYIM_REDIS_DB", 0),
		EtcdEndpoints:        splitValues(os.Getenv("RELAYIM_ETCD_ENDPOINTS")),
		UserRPCAddr:          os.Getenv("RELAYIM_USER_RPC_ADDR"),
		KafkaBrokers:         splitValues(os.Getenv("RELAYIM_KAFKA_BROKERS")),
		SendQueueSize:        optionalIntValue("RELAYIM_REALTIME_SEND_QUEUE_SIZE", 64),
		MessageRate:          optionalIntValue("RELAYIM_REALTIME_MESSAGE_RATE", 20),
		ReceiptRate:          optionalIntValue("RELAYIM_REALTIME_RECEIPT_RATE", 60),
		WriteWait:            optionalDurationValue("RELAYIM_REALTIME_WRITE_WAIT", 10*time.Second),
		PongWait:             optionalDurationValue("RELAYIM_REALTIME_PONG_WAIT", 60*time.Second),
		PingPeriod:           optionalDurationValue("RELAYIM_REALTIME_PING_PERIOD", 45*time.Second),
		LeaseTTL:             optionalDurationValue("RELAYIM_REALTIME_ROUTE_LEASE_TTL", 90*time.Second),
		LeaseRenew:           optionalDurationValue("RELAYIM_REALTIME_ROUTE_RENEW", 30*time.Second),
		RPCTimeout:           optionalDurationValue("RELAYIM_REALTIME_RPC_TIMEOUT", 3*time.Second),
		PublishTimeout:       optionalDurationValue("RELAYIM_MESSAGE_PUBLISH_TIMEOUT", 5*time.Second),
		MessageDedupeTTL:     optionalDurationValue("RELAYIM_MESSAGE_DEDUPE_TTL", 168*time.Hour),
		PublishLockTTL:       optionalDurationValue("RELAYIM_MESSAGE_PUBLISH_LOCK_TTL", 15*time.Second),
		DeliveryReadBlock:    optionalDurationValue("RELAYIM_DELIVERY_READ_BLOCK", time.Second),
		DeliveryClaimIdle:    optionalDurationValue("RELAYIM_DELIVERY_CLAIM_IDLE", 10*time.Second),
		DeliveryConsumerName: envValue("RELAYIM_DELIVERY_CONSUMER_NAME", os.Getenv("RELAYIM_REALTIME_NODE_ID")+"-"+strconv.Itoa(os.Getpid())),
		DeliveryBatchSize:    int64(optionalIntValue("RELAYIM_DELIVERY_BATCH_SIZE", 100)),
		DeliveryMaxAttempts:  int64(optionalIntValue("RELAYIM_DELIVERY_MAX_ATTEMPTS", 5)),
		MaxMessageBytes:      int64(optionalIntValue("RELAYIM_REALTIME_MAX_MESSAGE_BYTES", 65536)),
		ShutdownTimeout:      optionalDurationValue("RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second),
		Snowflake:            idgen.Config{WorkerID: int64(worker), DataCenterID: int64(datacenter)},
	}
	c.JWT = auth.TokenConfig{Issuer: envValue("RELAYIM_JWT_ISSUER", "relayim"), Audience: envValue("RELAYIM_JWT_AUDIENCE", "relayim-clients"), SigningKey: os.Getenv("RELAYIM_JWT_SIGNING_KEY"), AccessTTL: optionalDurationValue("RELAYIM_ACCESS_TOKEN_TTL", 15*time.Minute), RefreshTTL: optionalDurationValue("RELAYIM_REFRESH_TOKEN_TTL", 720*time.Hour), ClockSkew: optionalDurationValue("RELAYIM_JWT_CLOCK_SKEW", 30*time.Second), TokenPrefix: "Bearer", TokenSource: "header", SingleLogin: optionalBool("RELAYIM_SINGLE_LOGIN", true)}
	if c.AdvertiseAddr == "" {
		c.AdvertiseAddr = c.ListenAddr
	}
	return c, c.Validate()
}

func (c Config) Validate() error {
	for name, address := range map[string]string{"listen": c.ListenAddr, "advertise": c.AdvertiseAddr, "user RPC": c.UserRPCAddr} {
		if _, _, err := net.SplitHostPort(address); err != nil {
			return fmt.Errorf("realtime %s address: %w", name, err)
		}
	}
	if strings.TrimSpace(c.NodeID) == "" || strings.ContainsAny(c.NodeID, " /\\\r\n") {
		return errors.New("realtime node ID is required and must be path-safe")
	}
	publicURL, err := url.Parse(c.PublicWSURL)
	if err != nil || (publicURL.Scheme != "ws" && publicURL.Scheme != "wss") || publicURL.Host == "" || publicURL.Path != "/ws/chat" {
		return errors.New("realtime public WS URL must be ws/wss and end at /ws/chat")
	}
	if len(c.AllowedOrigins) == 0 {
		return errors.New("realtime allowed origins must not be empty")
	}
	for _, origin := range c.AllowedOrigins {
		u, parseErr := url.Parse(origin)
		if parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
			return fmt.Errorf("realtime origin %q is invalid", origin)
		}
	}
	if c.RedisAddr == "" || strings.TrimSpace(c.RedisNamespace) == "" || len(c.EtcdEndpoints) == 0 || len(c.KafkaBrokers) == 0 {
		return errors.New("realtime Redis namespace, etcd endpoints, and Kafka brokers are required")
	}
	if err = c.JWT.Validate(); err != nil {
		return err
	}
	if err = c.Snowflake.Validate(); err != nil {
		return err
	}
	if c.SendQueueSize < 1 || c.SendQueueSize > 4096 || c.MaxMessageBytes < 256 || c.MaxMessageBytes > 1<<20 {
		return errors.New("realtime queue or message size is invalid")
	}
	if c.WriteWait <= 0 || c.PongWait <= c.WriteWait || c.PingPeriod <= 0 || c.PingPeriod >= c.PongWait {
		return errors.New("realtime heartbeat durations are invalid")
	}
	if c.LeaseTTL <= c.PingPeriod || c.LeaseRenew <= 0 || c.LeaseRenew >= c.LeaseTTL || c.RPCTimeout <= 0 || c.ShutdownTimeout <= 0 {
		return errors.New("realtime lease, RPC, or shutdown duration is invalid")
	}
	if c.PublishTimeout <= 0 || c.PublishLockTTL <= c.PublishTimeout || c.MessageDedupeTTL <= c.PublishLockTTL {
		return errors.New("realtime message publish and dedupe durations are invalid")
	}
	if err = (DeliveryConsumerConfig{Namespace: c.RedisNamespace, NodeID: c.NodeID, ConsumerName: c.DeliveryConsumerName, ReadBlock: c.DeliveryReadBlock, ClaimIdle: c.DeliveryClaimIdle, BatchSize: c.DeliveryBatchSize, MaxDeliveries: c.DeliveryMaxAttempts}).Validate(); err != nil {
		return err
	}
	return nil
}

func envValue(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func splitValues(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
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
func optionalIntValue(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
func optionalBool(name string, fallback bool) bool {
	value, err := strconv.ParseBool(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
func optionalDurationValue(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
