package offline

import (
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
)

func validOfflineConfig() Config {
	return Config{ListenAddr: "127.0.0.1:8085", AdvertiseAddr: "127.0.0.1:8085", MySQLDSN: "relayim:local@tcp(127.0.0.1:3306)/relayim", RedisAddr: "127.0.0.1:6379", RedisNamespace: "relayim", IdentitySecret: strings.Repeat("s", 32), EtcdEndpoints: []string{"127.0.0.1:2379"}, KafkaBrokers: []string{"127.0.0.1:9092"}, KafkaMaxBytes: 1 << 20, ConsumeMinBackoff: time.Millisecond, ConsumeMaxBackoff: time.Second, ShutdownTimeout: time.Second, HotCacheTTL: 8 * 24 * time.Hour, Snowflake: idgen.Config{WorkerID: 4, DataCenterID: 0}, Canal: canalConfig()}
}
func TestOfflineConfigRejectsShortHotRetentionAndInvalidCanal(t *testing.T) {
	config := validOfflineConfig()
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	config.HotCacheTTL = HotRetention - time.Second
	if err := config.Validate(); err == nil {
		t.Fatal("short hot retention accepted")
	}
	config = validOfflineConfig()
	config.Canal.Port = 0
	if err := config.Validate(); err == nil {
		t.Fatal("invalid Canal accepted")
	}
}
