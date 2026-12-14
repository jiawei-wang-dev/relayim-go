package schema_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/migrate"
)

var createTablePattern = regexp.MustCompile("CREATE TABLE IF NOT EXISTS `([^`]+)`")

func TestDomainMigrationDefinesRequiredTablesAndIndexes(t *testing.T) {
	migrations, err := migrate.LoadDirectory(repositoryPath(t, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) != 11 {
		t.Fatalf("migration order mismatch: %#v", migrations)
	}
	for i, migration := range migrations {
		if migration.Version != int64(i+1) {
			t.Fatalf("unexpected migration version %d at index %d", migration.Version, i)
		}
	}
	schema := migrations[1].SQL
	expectedTables := []string{
		"user", "user_balance", "balance_log", "apply_friend", "friend", "session", "user_session",
		"message", "system_notification", "red_packet", "red_packet_receive", "outbox_event", "dead_letter_event",
	}
	var actualTables []string
	for _, match := range createTablePattern.FindAllStringSubmatch(schema, -1) {
		actualTables = append(actualTables, match[1])
	}
	if strings.Join(actualTables, ",") != strings.Join(expectedTables, ",") {
		t.Fatalf("domain tables changed: got %v want %v", actualTables, expectedTables)
	}
	for _, table := range expectedTables {
		assertContains(t, schema, "CREATE TABLE IF NOT EXISTS `"+table+"`")
	}
	for _, index := range []string{
		"uk_message_sender_client", "idx_message_session_cursor", "idx_user_session_ack",
		"idx_balance_log_user_created", "idx_balance_log_related", "idx_balance_log_type_related",
		"uk_apply_friend_pair", "uk_red_packet_receive_packet_receiver", "idx_red_packet_status_expiry",
		"idx_outbox_status_retry", "idx_outbox_aggregate", "idx_outbox_event_created",
	} {
		assertContains(t, schema, "`"+index+"`")
	}
	for _, column := range []string{"`last_ack_message_id` BIGINT NOT NULL DEFAULT 0", "`last_ack_time` DATETIME(3) NULL", "`client_message_id` VARCHAR(64) NULL"} {
		assertContains(t, schema, column)
	}
	if regexp.MustCompile(`(?i)\b(float|double|decimal)\b`).MatchString(schema) {
		t.Fatal("monetary schema must not use floating-point or decimal columns")
	}
	if strings.Contains(schema, "consumer_dedup") {
		t.Fatal("consumer_dedup must not be added without a missing natural idempotency key")
	}
	socialSchema := migrations[2].SQL
	for _, required := range []string{"CREATE TABLE IF NOT EXISTS `single_session_pair`", "PRIMARY KEY (`user_low_id`, `user_high_id`)", "UNIQUE KEY `uk_single_session_pair_session` (`session_id`)", "CHECK (`user_low_id` < `user_high_id`)"} {
		assertContains(t, socialSchema, required)
	}
	reliabilitySchema := migrations[3].SQL
	for _, required := range []string{"client_request_id VARCHAR(64)", "message_id BIGINT", "uk_red_packet_sender_request", "uk_red_packet_message", "locked_by VARCHAR(128)", "locked_until DATETIME(3)", "idx_outbox_claim", "uk_balance_log_business_effect"} {
		assertContains(t, reliabilitySchema, required)
	}
	recoverySchema := migrations[4].SQL
	for _, required := range []string{"CREATE TABLE IF NOT EXISTS `red_packet_claim_failure`", "PRIMARY KEY (`claim_id`)", "original_stream_id", "retry_reason", "retry_count", "idx_red_packet_claim_failure_replay"} {
		assertContains(t, recoverySchema, required)
	}
	auditSchema := migrations[5].SQL
	for _, required := range []string{"CREATE TABLE IF NOT EXISTS `red_packet_outbox_replay_audit`", "requested_by", "previous_retry_count", "idx_red_packet_outbox_replay_event"} {
		assertContains(t, auditSchema, required)
	}
	receiptSchema := migrations[6].SQL
	for _, required := range []string{"receiver_id BIGINT", "last_read_message_id BIGINT", "last_read_message_created_time DATETIME(3)", "last_read_time DATETIME(3)", "CREATE TABLE IF NOT EXISTS message_delivery_receipt", "PRIMARY KEY (message_id, receiver_user_id)", "idx_user_session_read"} {
		assertContains(t, receiptSchema, required)
	}
	for _, required := range []string{"offline_sequence BIGINT NOT NULL AUTO_INCREMENT", "idx_message_session_offline", "message_session_write_lock", "last_ack_offline_sequence", "message_publish_identity"} {
		assertContains(t, migrations[7].SQL, required)
	}
	for _, required := range []string{"chat_attachment", "chat_revision", "chat_state", "chat_mention", "chat_favorite", "uk_chat_changes", "uk_attachment_sender_client"} {
		assertContains(t, migrations[9].SQL, required)
	}
	for _, required := range []string{"uk_attachment_published", "fk_attachment_member", "uk_favorite_active", "uk_mention_active", "deleted_at", "active_link", "ready_at"} {
		assertContains(t, migrations[10].SQL, required)
	}
}

func TestDownMigrationCoversAllDomainTables(t *testing.T) {
	content, err := os.ReadFile(repositoryPath(t, "migrations", "000002_create_domain_schema.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(content), "DROP TABLE IF EXISTS"); count != 13 {
		t.Fatalf("down migration drops %d tables, want 13", count)
	}
}

func assertContains(t *testing.T, value, expected string) {
	t.Helper()
	if !strings.Contains(value, expected) {
		t.Fatalf("schema missing %q", expected)
	}
}

func repositoryPath(t *testing.T, elements ...string) string {
	t.Helper()
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve schema test path")
	}
	parts := append([]string{filepath.Dir(current), "..", ".."}, elements...)
	return filepath.Clean(filepath.Join(parts...))
}
