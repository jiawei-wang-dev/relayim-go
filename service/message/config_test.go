package message

import (
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
)

func TestMessageWorkerConfigValidatesScaleAndLifecycle(t *testing.T) {
	config := Config{ListenAddr: "127.0.0.1:8084", MySQLDSN: "relayim@tcp(localhost)/relayim", RedisAddr: "127.0.0.1:6379", RedisNamespace: "relayim", KafkaBrokers: []string{"127.0.0.1:9092"}, UserRPCAddr: "127.0.0.1:8082", Snowflake: idgen.Config{WorkerID: 3}, MaxGroupMembers: 5000, KafkaMaxBytes: 1 << 20, ConsumeMinBackoff: time.Millisecond, ConsumeMaxBackoff: time.Second, ShutdownTimeout: time.Second}
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	config.MaxGroupMembers = 0
	if err := config.Validate(); err == nil {
		t.Fatal("zero group routing limit was accepted")
	}
	config.MaxGroupMembers = 5000
	config.ConsumeMaxBackoff = 0
	if err := config.Validate(); err == nil {
		t.Fatal("invalid consumer backoff was accepted")
	}
}
