package schema_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/migrate"
	messageService "github.com/jiawei-wang-dev/relayim-go/service/message"
	"github.com/jiawei-wang-dev/relayim-go/service/model"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

const integrationDatabase = "relayim_phase2_test"

func TestMySQL8MigrationIntegration(t *testing.T) {
	adminDSN := os.Getenv("RELAYIM_TEST_MYSQL_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("RELAYIM_TEST_MYSQL_ADMIN_DSN is not set")
	}
	config, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse integration DSN: %v", err)
	}
	config.DBName = ""
	config.ParseTime = true
	config.Loc = time.UTC
	admin, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var version string
	if err := admin.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
		t.Fatalf("read MySQL version: %v", err)
	}
	if !strings.HasPrefix(version, "8.0.") {
		t.Fatalf("integration test requires MySQL 8.0, got %s", version)
	}
	if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS `"+integrationDatabase+"`"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+integrationDatabase+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupContext, "DROP DATABASE IF EXISTS `"+integrationDatabase+"`")
	}()

	config.DBName = integrationDatabase
	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrations, err := migrate.LoadDirectory(repositoryPath(t, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	runner := migrate.Runner{DB: db, LockTimeout: 10 * time.Second}
	if err := runner.Up(ctx, migrations); err != nil {
		t.Fatalf("initialize empty database: %v", err)
	}
	if err := runner.Up(ctx, migrations); err != nil {
		t.Fatalf("repeat migrations: %v", err)
	}

	assertDomainTables(t, ctx, db)
	assertSchemaColumnsAndIndexes(t, ctx, db)
	assertUniqueConstraints(t, ctx, db)
	assertMonotonicACK(t, ctx, db)
	assertReceiptSchema(t, ctx, db)
	assertConcurrentReceipts(t, ctx, db)

	var applied int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM relayim_schema_migrations").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(migrations) {
		t.Fatalf("migration ledger has %d rows, want %d", applied, len(migrations))
	}
}

func assertConcurrentReceipts(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	created := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.ExecContext(ctx, `INSERT INTO user_session (user_id,session_id,role) VALUES (501,600,0),(502,600,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message (message_id,sender_id,receiver_id,session_id,client_message_id,type,content,session_type,created_time) VALUES (701,501,502,600,'receipt-701',1,'first',0,?),(702,501,502,600,'receipt-702',1,'second',0,?)`, created, created); err != nil {
		t.Fatal(err)
	}
	store, err := messageService.NewSQLReceiptStore(sqlx.NewSqlConnFromDB(db))
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	errorsSeen := make(chan error, 4)
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, receiptErr := store.RecordDelivery(ctx, event.DeliveryAckPayload{MessageID: 701, SessionID: 600, ReceiverUserID: 502, AcknowledgedAt: created.Add(time.Second)})
			errorsSeen <- receiptErr
		}()
	}
	for _, messageID := range []int64{701, 702} {
		wait.Add(1)
		go func(id int64) {
			defer wait.Done()
			_, readErr := store.AdvanceRead(ctx, event.ReadAckPayload{MessageID: id, SessionID: 600, ReaderUserID: 502, AcknowledgedAt: created.Add(time.Second)})
			errorsSeen <- readErr
		}(messageID)
	}
	wait.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		if err != nil {
			t.Fatal(err)
		}
	}
	var receiptCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM message_delivery_receipt WHERE message_id=701 AND receiver_user_id=502`).Scan(&receiptCount); err != nil || receiptCount != 1 {
		t.Fatalf("delivery receipt count=%d err=%v", receiptCount, err)
	}
	var readCursor int64
	if err := db.QueryRowContext(ctx, `SELECT last_read_message_id FROM user_session WHERE user_id=502 AND session_id=600`).Scan(&readCursor); err != nil || readCursor != 702 {
		t.Fatalf("read cursor=%d err=%v", readCursor, err)
	}
}

func assertReceiptSchema(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	for _, item := range [][2]string{{"message", "receiver_id"}, {"user_session", "last_read_message_id"}, {"user_session", "last_read_message_created_time"}, {"user_session", "last_read_time"}} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=? AND table_name=? AND column_name=?`, integrationDatabase, item[0], item[1]).Scan(&count); err != nil || count != 1 {
			t.Fatalf("missing receipt column %s.%s: count=%d err=%v", item[0], item[1], count, err)
		}
	}
	var tableCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=? AND table_name='message_delivery_receipt'`, integrationDatabase).Scan(&tableCount); err != nil || tableCount != 1 {
		t.Fatalf("missing delivery receipt table: count=%d err=%v", tableCount, err)
	}
}

func assertMonotonicACK(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(ctx, `INSERT INTO user_session
(user_id, session_id, role) VALUES (10, 20, 0)`); err != nil {
		t.Fatal(err)
	}
	store, err := model.NewStore(sqlx.NewSqlConnFromDB(db))
	if err != nil {
		t.Fatal(err)
	}
	advanced, err := store.AdvanceSessionACK(ctx, 10, 20, 200, time.Now())
	if err != nil || !advanced {
		t.Fatalf("advance ACK: advanced=%v error=%v", advanced, err)
	}
	advanced, err = store.AdvanceSessionACK(ctx, 10, 20, 100, time.Now())
	if err != nil || advanced {
		t.Fatalf("regress ACK: advanced=%v error=%v", advanced, err)
	}
	var stored int64
	if err := db.QueryRowContext(ctx, `SELECT last_ack_message_id FROM user_session
WHERE user_id = 10 AND session_id = 20`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 200 {
		t.Fatalf("stored ACK = %d, want 200", stored)
	}
}

func assertDomainTables(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	tables := []string{
		"user", "user_balance", "balance_log", "apply_friend", "friend", "session", "user_session",
		"message", "system_notification", "red_packet", "red_packet_receive", "outbox_event", "dead_letter_event", "single_session_pair", "message_delivery_receipt",
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(tables)), ",")
	args := make([]any, 0, len(tables)+1)
	args = append(args, integrationDatabase)
	for _, table := range tables {
		args = append(args, table)
	}
	var count int
	query := fmt.Sprintf("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_name IN (%s)", placeholders)
	if err := db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(tables) {
		t.Fatalf("found %d domain tables, want %d", count, len(tables))
	}
}

func assertSchemaColumnsAndIndexes(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	for _, item := range [][2]string{
		{"user_session", "last_ack_message_id"}, {"user_session", "last_ack_time"},
		{"message", "client_message_id"}, {"outbox_event", "published_time"}, {"dead_letter_event", "payload_digest"},
	} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
WHERE table_schema = ? AND table_name = ? AND column_name = ?`, integrationDatabase, item[0], item[1]).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("missing column %s.%s", item[0], item[1])
		}
	}
	for _, item := range [][2]string{
		{"message", "uk_message_sender_client"}, {"message", "idx_message_session_cursor"},
		{"user_session", "idx_user_session_ack"}, {"balance_log", "idx_balance_log_user_created"},
		{"balance_log", "idx_balance_log_related"}, {"balance_log", "idx_balance_log_type_related"},
		{"red_packet_receive", "uk_red_packet_receive_packet_receiver"}, {"outbox_event", "idx_outbox_status_retry"},
	} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics
WHERE table_schema = ? AND table_name = ? AND index_name = ?`, integrationDatabase, item[0], item[1]).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count < 1 {
			t.Fatalf("missing index %s.%s", item[0], item[1])
		}
	}
}

func assertUniqueConstraints(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(ctx, `INSERT INTO message
(message_id, sender_id, session_id, client_message_id, type, content, session_type)
VALUES (1, 10, 20, 'client-1', 0, 'first', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message
(message_id, sender_id, session_id, client_message_id, type, content, session_type)
VALUES (2, 10, 20, 'client-1', 0, 'duplicate', 0)`); err == nil {
		t.Fatal("message sender/client unique key accepted a duplicate")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message
(message_id, sender_id, session_id, client_message_id, type, content, session_type)
VALUES (5, 10, 20, '', 0, 'invalid', 0)`); err == nil {
		t.Fatal("message client id check accepted an empty string")
	}
	for _, messageID := range []int64{3, 4} {
		if _, err := db.ExecContext(ctx, `INSERT INTO message
(message_id, sender_id, session_id, client_message_id, type, content, session_type)
VALUES (?, 10, 20, NULL, 0, 'legacy', 0)`, messageID); err != nil {
			t.Fatalf("legacy NULL client id must remain compatible: %v", err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO apply_friend
(apply_friend_id, sender_id, receiver_id, message) VALUES (1, 10, 11, 'hello')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO apply_friend
(apply_friend_id, sender_id, receiver_id, message) VALUES (2, 10, 11, 'duplicate')`); err == nil {
		t.Fatal("friend application pair unique key accepted a duplicate")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO red_packet_receive
(red_packet_receive_id, red_packet_id, receiver_id, amount) VALUES (1, 100, 11, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO red_packet_receive
(red_packet_receive_id, red_packet_id, receiver_id, amount) VALUES (2, 100, 11, 1)`); err == nil {
		t.Fatal("red packet receive unique key accepted a duplicate")
	}
}
