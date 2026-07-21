package redpacket

import (
	"strings"
	"testing"
)

func setValidConfig(t *testing.T) {
	t.Helper()
	values := map[string]string{
		"RELAYIM_REDPACKET_SNOWFLAKE_WORKER_ID":     "5",
		"RELAYIM_REDPACKET_SNOWFLAKE_DATACENTER_ID": "0",
		"RELAYIM_REDPACKET_NODE_ID":                 "node-a",
		"RELAYIM_MYSQL_DSN":                         "relayim:secret@tcp(localhost:3306)/relayim",
		"RELAYIM_REDIS_ADDR":                        "localhost:6379",
		"RELAYIM_INTERNAL_IDENTITY_SECRET":          strings.Repeat("x", 32),
		"RELAYIM_USER_RPC_ADDR":                     "localhost:8082",
		"RELAYIM_ETCD_ENDPOINTS":                    "localhost:2379",
		"RELAYIM_KAFKA_BROKERS":                     "localhost:9092",
	}
	for name, value := range values {
		t.Setenv(name, value)
	}
}

func TestConfigRejectsSnowflakeAndRecoveryWindowBounds(t *testing.T) {
	setValidConfig(t)
	t.Setenv("RELAYIM_REDPACKET_SNOWFLAKE_WORKER_ID", "32")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("out-of-range Snowflake worker accepted")
	}
	setValidConfig(t)
	t.Setenv("RELAYIM_REDPACKET_VALID_FOR", "24h")
	t.Setenv("RELAYIM_REDPACKET_PROCESSING_TIMEOUT", "2h")
	t.Setenv("RELAYIM_REDPACKET_STATE_TTL", "25h")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("TTL shorter than validity plus recovery window accepted")
	}
}

func TestConfigAcceptsPublicRedPacketDefaultsWithRequiredValues(t *testing.T) {
	setValidConfig(t)
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.RelayMaxDeliveries != 20 || config.BatchSize != 100 {
		t.Fatalf("unexpected bounded defaults: %+v", config)
	}
}
