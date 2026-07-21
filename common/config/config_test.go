package config_test

import (
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/config"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
)

func lookup(values map[string]string) config.LookupEnv {
	return func(key string) (string, bool) {
		value, exists := values[key]
		return value, exists
	}
}

func TestLoadValidatesRequiredSnowflakeConfiguration(t *testing.T) {
	_, err := config.Load(lookup(map[string]string{
		"RELAYIM_SNOWFLAKE_DATACENTER_ID": "0",
	}))
	testutil.Error(t, err)
	if !strings.Contains(err.Error(), "RELAYIM_SNOWFLAKE_WORKER_ID") {
		t.Fatalf("missing variable was not identified: %v", err)
	}
}

func TestLoadRejectsOutOfRangeSnowflakeConfiguration(t *testing.T) {
	_, err := config.Load(lookup(map[string]string{
		"RELAYIM_SNOWFLAKE_WORKER_ID":     "32",
		"RELAYIM_SNOWFLAKE_DATACENTER_ID": "0",
	}))
	testutil.Error(t, err)
	if !strings.Contains(err.Error(), "outside") {
		t.Fatalf("range error lacks detail: %v", err)
	}
}

func TestLoadBuildsValidatedRuntimeConfiguration(t *testing.T) {
	runtime, err := config.Load(lookup(map[string]string{
		"RELAYIM_APP_NAME":                "relayim-foundation",
		"RELAYIM_ENVIRONMENT":             "test",
		"RELAYIM_SNOWFLAKE_WORKER_ID":     "3",
		"RELAYIM_SNOWFLAKE_DATACENTER_ID": "4",
		"RELAYIM_KAFKA_ENABLED":           "true",
		"RELAYIM_KAFKA_BROKERS":           "127.0.0.1:9092",
		"RELAYIM_KAFKA_TOPICS":            "relayim-events",
		"RELAYIM_ETCD_ENABLED":            "true",
		"RELAYIM_ETCD_ENDPOINTS":          "127.0.0.1:2379",
		"RELAYIM_ETCD_SERVICE_KEY":        "/relayim/services/foundation",
		"RELAYIM_ADVERTISE_ADDRESS":       "127.0.0.1:8080",
		"RELAYIM_ETCD_LEASE_TTL":          "15s",
	}))
	testutil.NoError(t, err)
	testutil.Equal(t, int64(4*32+3), runtime.Snowflake.NodeID())
	testutil.Equal(t, []string{"relayim-events"}, runtime.Kafka.Topics)
}
