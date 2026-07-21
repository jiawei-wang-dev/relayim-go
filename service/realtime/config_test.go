package realtime

import (
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
)

func TestConfigRejectsUnsafeHeartbeatAndLease(t *testing.T) {
	config := validConfigForValidation()
	config.PingPeriod = config.PongWait
	if err := config.Validate(); err == nil {
		t.Fatal("ping period >= pong wait was accepted")
	}
	config = validConfigForValidation()
	config.LeaseRenew = config.LeaseTTL
	if err := config.Validate(); err == nil {
		t.Fatal("lease renewal >= TTL was accepted")
	}
}

func TestConfigRejectsWildcardOrMissingOrigin(t *testing.T) {
	config := validConfigForValidation()
	config.AllowedOrigins = nil
	if err := config.Validate(); err == nil {
		t.Fatal("empty origin allowlist was accepted")
	}
	config = validConfigForValidation()
	config.AllowedOrigins = []string{"*"}
	if err := config.Validate(); err == nil {
		t.Fatal("wildcard origin was accepted")
	}
}

func validConfigForValidation() Config {
	return Config{ListenAddr: "127.0.0.1:8083", AdvertiseAddr: "127.0.0.1:8083", PublicWSURL: "ws://127.0.0.1:8083/ws/chat", NodeID: "node-a", AllowedOrigins: []string{"https://relayim.example"}, RedisAddr: "127.0.0.1:6379", RedisNamespace: "relayim", EtcdEndpoints: []string{"127.0.0.1:2379"}, UserRPCAddr: "127.0.0.1:8082", KafkaBrokers: []string{"127.0.0.1:9092"}, JWT: auth.TokenConfig{Issuer: "relayim", Audience: "clients", SigningKey: strings.Repeat("s", 32), AccessTTL: time.Minute, RefreshTTL: time.Hour, ClockSkew: time.Second, TokenPrefix: "Bearer", TokenSource: "header"}, Snowflake: idgen.Config{}, SendQueueSize: 64, WriteWait: time.Second, PongWait: 10 * time.Second, PingPeriod: 5 * time.Second, LeaseTTL: 30 * time.Second, LeaseRenew: 10 * time.Second, RPCTimeout: time.Second, PublishTimeout: time.Second, MessageDedupeTTL: time.Hour, PublishLockTTL: 5 * time.Second, DeliveryReadBlock: 100 * time.Millisecond, DeliveryClaimIdle: time.Second, DeliveryConsumerName: "node-a-test", DeliveryBatchSize: 100, DeliveryMaxAttempts: 5, MaxMessageBytes: 65536, ShutdownTimeout: time.Second}
}
