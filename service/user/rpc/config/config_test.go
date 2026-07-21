package config

import "testing"

func TestLoadRequiresExplicitRPCSnowflakePair(t *testing.T) {
	t.Setenv("RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID", "")
	t.Setenv("RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID", "")
	if _, err := Load(); err == nil {
		t.Fatal("missing RPC Snowflake pair was accepted")
	}
}

func TestLoadValidatesRPCDependencies(t *testing.T) {
	t.Setenv("RELAYIM_USER_RPC_LISTEN_ADDR", "127.0.0.1:8082")
	t.Setenv("RELAYIM_USER_RPC_ADVERTISE_ADDR", "127.0.0.1:8082")
	t.Setenv("RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID", "1")
	t.Setenv("RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID", "0")
	t.Setenv("RELAYIM_MYSQL_DSN", "relayim:example@tcp(127.0.0.1:3306)/relayim")
	t.Setenv("RELAYIM_REDIS_ADDR", "127.0.0.1:6379")
	t.Setenv("RELAYIM_ETCD_ENDPOINTS", "127.0.0.1:2379")
	config, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if config.Snowflake.NodeID() != 1 {
		t.Fatalf("node ID %d, want 1", config.Snowflake.NodeID())
	}
}
