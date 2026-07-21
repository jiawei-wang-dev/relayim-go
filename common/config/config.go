package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/etcd"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/common/kafka"
)

var appNamePattern = regexp.MustCompile(`^relayim(?:-[a-z0-9]+)*$`)

type LookupEnv func(string) (string, bool)

type Runtime struct {
	AppName         string
	Environment     string
	ShutdownTimeout time.Duration
	Snowflake       idgen.Config
	KafkaEnabled    bool
	Kafka           kafka.Config
	EtcdEnabled     bool
	Etcd            etcd.RegisterOptions
}

func LoadFromEnv() (Runtime, error) {
	return Load(os.LookupEnv)
}

func Load(lookup LookupEnv) (Runtime, error) {
	if lookup == nil {
		return Runtime{}, errors.New("load config: environment lookup is nil")
	}
	workerID, err := requiredInt64(lookup, "RELAYIM_SNOWFLAKE_WORKER_ID")
	if err != nil {
		return Runtime{}, err
	}
	datacenterID, err := requiredInt64(lookup, "RELAYIM_SNOWFLAKE_DATACENTER_ID")
	if err != nil {
		return Runtime{}, err
	}
	shutdownTimeout, err := durationValue(lookup, "RELAYIM_SHUTDOWN_TIMEOUT", 10*time.Second)
	if err != nil {
		return Runtime{}, err
	}
	kafkaEnabled, err := boolValue(lookup, "RELAYIM_KAFKA_ENABLED", false)
	if err != nil {
		return Runtime{}, err
	}
	etcdEnabled, err := boolValue(lookup, "RELAYIM_ETCD_ENABLED", false)
	if err != nil {
		return Runtime{}, err
	}
	leaseTTL, err := durationValue(lookup, "RELAYIM_ETCD_LEASE_TTL", 10*time.Second)
	if err != nil {
		return Runtime{}, err
	}

	runtime := Runtime{
		AppName:         stringValue(lookup, "RELAYIM_APP_NAME", "relayim-foundation"),
		Environment:     stringValue(lookup, "RELAYIM_ENVIRONMENT", "development"),
		ShutdownTimeout: shutdownTimeout,
		Snowflake: idgen.Config{
			WorkerID:     workerID,
			DataCenterID: datacenterID,
		},
		KafkaEnabled: kafkaEnabled,
		Kafka: kafka.Config{
			Brokers: listValue(lookup, "RELAYIM_KAFKA_BROKERS"),
			Topics:  listValue(lookup, "RELAYIM_KAFKA_TOPICS"),
		},
		EtcdEnabled: etcdEnabled,
		Etcd: etcd.RegisterOptions{
			Endpoints:       listValue(lookup, "RELAYIM_ETCD_ENDPOINTS"),
			ServiceKey:      stringValue(lookup, "RELAYIM_ETCD_SERVICE_KEY", ""),
			AdvertiseAddr:   stringValue(lookup, "RELAYIM_ADVERTISE_ADDRESS", ""),
			LeaseTTL:        leaseTTL,
			DialTimeout:     5 * time.Second,
			ShutdownTimeout: shutdownTimeout,
		},
	}
	if err := runtime.Validate(); err != nil {
		return Runtime{}, fmt.Errorf("validate config: %w", err)
	}
	return runtime, nil
}

func (r Runtime) Validate() error {
	if !appNamePattern.MatchString(r.AppName) {
		return fmt.Errorf("app name %q must use the relayim namespace", r.AppName)
	}
	switch r.Environment {
	case "development", "test", "staging", "production":
	default:
		return fmt.Errorf("environment %q is not supported", r.Environment)
	}
	if r.ShutdownTimeout <= 0 {
		return errors.New("shutdown timeout must be positive")
	}
	if err := r.Snowflake.Validate(); err != nil {
		return err
	}
	if r.KafkaEnabled {
		if err := r.Kafka.Validate(); err != nil {
			return err
		}
	}
	if r.EtcdEnabled {
		if err := r.Etcd.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func requiredInt64(lookup LookupEnv, key string) (int64, error) {
	value, exists := lookup(key)
	if !exists || strings.TrimSpace(value) == "" {
		return 0, fmt.Errorf("load config: %s is required", key)
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("load config: %s must be an integer: %w", key, err)
	}
	return parsed, nil
}

func boolValue(lookup LookupEnv, key string, fallback bool) (bool, error) {
	value, exists := lookup(key)
	if !exists || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return false, fmt.Errorf("load config: %s must be a boolean: %w", key, err)
	}
	return parsed, nil
}

func durationValue(lookup LookupEnv, key string, fallback time.Duration) (time.Duration, error) {
	value, exists := lookup(key)
	if !exists || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("load config: %s must be a duration: %w", key, err)
	}
	return parsed, nil
}

func stringValue(lookup LookupEnv, key, fallback string) string {
	value, exists := lookup(key)
	if !exists || strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func listValue(lookup LookupEnv, key string) []string {
	value, exists := lookup(key)
	if !exists {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			result = append(result, item)
		}
	}
	return result
}
