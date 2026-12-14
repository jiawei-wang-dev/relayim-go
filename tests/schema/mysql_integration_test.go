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
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/migrate"
	messageService "github.com/jiawei-wang-dev/relayim-go/service/message"
	"github.com/jiawei-wang-dev/relayim-go/service/model"
	"github.com/jiawei-wang-dev/relayim-go/service/offline"
	"github.com/prometheus/client_golang/prometheus"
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
	if err := runner.Up(ctx, migrations[:7]); err != nil {
		t.Fatalf("initialize baseline database: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO user_session (user_id,session_id,role,last_ack_message_id) VALUES (901,902,0,930)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message (message_id,sender_id,session_id,type,content,session_type)
VALUES (920,901,902,1,'previously skipped',0),(930,901,902,1,'previously acknowledged',0)`); err != nil {
		t.Fatal(err)
	}
	if err := runner.Up(ctx, migrations); err != nil {
		t.Fatalf("upgrade existing database: %v", err)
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
	assertOfflineSequence(t, ctx, db)
	assertPublishIdentity(t, ctx, db)
	t.Run("sub-millisecond replay", func(t *testing.T) { assertMessageTimeReplay(t, ctx, db) })
	t.Run("own read summaries", func(t *testing.T) { assertOwnReadSummaries(t, ctx, db) })
	t.Run("summary pagination and first unread window", func(t *testing.T) { assertSummaryPaginationAndReadWindow(t, ctx, db) })
	t.Run("social friend listing and literal wildcard search", func(t *testing.T) { assertSocialFriendList(t, ctx, db) })
	assertConcurrentOfflineCommitOrder(t, ctx, db)
	t.Run("outbox metrics with strict SQL mode", func(t *testing.T) { assertOutboxMetrics(t, db) })
	repository, _ := offline.NewSQLRepository(sqlx.NewSqlConnFromDB(db))
	service, _ := offline.NewService(repository, offline.CacheFallback{})
	replay, ack, err := service.Pull(ctx, 901, 902, 2)
	if err != nil || ack != 0 || len(replay) != 2 {
		t.Fatalf("upgrade replay=%v ack=%d err=%v", replay, ack, err)
	}

	var applied int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM relayim_schema_migrations").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(migrations) {
		t.Fatalf("migration ledger has %d rows, want %d", applied, len(migrations))
	}
}

func assertOutboxMetrics(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO outbox_event(event_id,aggregate_type,aggregate_id,event_type,event_version,payload,status,locked_by,locked_until) VALUES
(911001,'test','1','relayim.notification.created',1,'{}',0,NULL,NULL),
(911002,'test','2','relayim.notification.created',1,'{}',0,'expired',UTC_TIMESTAMP(3)-INTERVAL 1 HOUR),
(911003,'test','3','relayim.notification.created',1,'{}',0,'active',UTC_TIMESTAMP(3)+INTERVAL 1 HOUR),
(911004,'test','4','relayim.notification.created',1,'{}',2,NULL,NULL),
(911005,'test','5','relayim.notification.created',1,'{}',1,NULL,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	registry := prometheus.NewRegistry()
	metric, err := relaymetrics.New("schema-test", registry)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	relaymetrics.RunSQLStateCollector(ctx, metric, sqlx.NewSqlConnFromDB(db), 10*time.Millisecond, nil)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]float64{}
		for _, family := range families {
			if family.GetName() != "relayim_outbox_events" {
				continue
			}
			for _, sample := range family.Metric {
				var eventType, status string
				for _, label := range sample.Label {
					switch label.GetName() {
					case "event_type":
						eventType = label.GetValue()
					case "status":
						status = label.GetValue()
					}
				}
				if eventType == "relayim.notification.created" {
					counts[status] = sample.GetGauge().GetValue()
				}
			}
		}
		if counts["pending"] == 2 && counts["processing"] == 1 && counts["terminal_failed"] == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("strict-mode outbox collector did not publish pending=2, processing=1, terminal_failed=1")
}

func TestMySQLMigrationResumesAfterEveryOfflineDDLStage(t *testing.T) {
	adminDSN := os.Getenv("RELAYIM_TEST_MYSQL_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("RELAYIM_TEST_MYSQL_ADMIN_DSN is not set")
	}
	config, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	config.DBName, config.ParseTime, config.Loc = "", true, time.UTC
	admin, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	migrations, err := migrate.LoadDirectory(repositoryPath(t, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	statements, err := migrate.SplitStatements(migrations[7].SQL)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []int{1, 2, 3, 4, 5} {
		t.Run(fmt.Sprintf("after_statement_%d", prefix), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			name := fmt.Sprintf("relayim_resume_%d_%d", os.Getpid(), prefix)
			if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+name+"`"); err != nil {
				t.Fatal(err)
			}
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
				defer stop()
				if _, err := admin.ExecContext(cleanup, "DROP DATABASE `"+name+"`"); err != nil {
					t.Errorf("cleanup database: %v", err)
				}
			}()
			target := *config
			target.DBName = name
			db, err := sql.Open("mysql", target.FormatDSN())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			runner := migrate.Runner{DB: db, LockTimeout: 5 * time.Second}
			if err := runner.Up(ctx, migrations[:7]); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO user_session (user_id,session_id,role,last_ack_message_id) VALUES (1,2,0,3)`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO message (message_id,sender_id,session_id,type,content,session_type) VALUES (3,1,2,1,'preserve',0)`); err != nil {
				t.Fatal(err)
			}
			// Simulate a process disappearing after committed SQL but before
			// the migration's overall ledger entry.
			for _, statement := range statements[:prefix] {
				if _, err := db.ExecContext(ctx, statement); err != nil {
					t.Fatal(err)
				}
			}
			if err := runner.Up(ctx, migrations); err != nil {
				t.Fatalf("resume: %v", err)
			}
			var ack, count int
			if err := db.QueryRowContext(ctx, "SELECT last_ack_message_id FROM user_session WHERE user_id=1 AND session_id=2").Scan(&ack); err != nil || ack != 0 {
				t.Fatalf("reset ack=%d err=%v", ack, err)
			}
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM message WHERE message_id=3").Scan(&count); err != nil || count != 1 {
				t.Fatalf("preserved messages=%d err=%v", count, err)
			}
			if _, err := db.ExecContext(ctx, "UPDATE user_session SET last_ack_message_id=3 WHERE user_id=1 AND session_id=2"); err != nil {
				t.Fatal(err)
			}
			if err := runner.Up(ctx, migrations); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRowContext(ctx, "SELECT last_ack_message_id FROM user_session WHERE user_id=1 AND session_id=2").Scan(&ack); err != nil || ack != 3 {
				t.Fatalf("repeated migration reset progress ack=%d err=%v", ack, err)
			}
		})
	}
}

func assertPublishIdentity(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	store, _ := messageService.NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	now := time.Now().UTC().Truncate(time.Millisecond)
	first := event.MessagePayload{MessageID: 851, ClientMessageID: "persistent-retry", SessionID: 850, SenderID: 848, ReceiverID: 849, MessageType: 1, Content: "same request", CreatedTime: now}
	reserve := func(payload event.MessagePayload) (event.MessageEvent, bool) {
		t.Helper()
		proposal := event.NewMessage(fmt.Sprintf("test-event-%d", payload.MessageID), "", "", now, payload)
		body, err := event.EncodeMessage(proposal)
		if err != nil {
			t.Fatal(err)
		}
		canonical, stored, err := store.ReserveIdentity(ctx, proposal, body)
		if err != nil {
			t.Fatal(err)
		}
		value, err := event.DecodeMessage(canonical)
		if err != nil {
			t.Fatal(err)
		}
		return value, stored
	}
	original, stored := reserve(first)
	if stored || original.Payload.MessageID != first.MessageID {
		t.Fatalf("initial reservation=%+v stored=%v", original, stored)
	}
	retry := first
	retry.MessageID++
	value, stored := reserve(retry)
	if stored || value.EventID != original.EventID || value.Payload.MessageID != first.MessageID {
		t.Fatalf("recovered reservation=%+v stored=%v", value, stored)
	}
	if _, err := store.InsertIdempotent(ctx, original.Payload); err != nil {
		t.Fatal(err)
	}
	value, stored = reserve(retry)
	if !stored || value.Payload.MessageID != first.MessageID {
		t.Fatalf("recovered stored message=%+v stored=%v", value, stored)
	}
	if stats, err := store.IdentityStats(ctx); err != nil || stats.Rows != 0 {
		t.Fatalf("stored reservation was not removed atomically: stats=%+v err=%v", stats, err)
	}
	originalBytes, err := event.EncodeMessage(original)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message_publish_identity(sender_id,client_message_id,event_payload) VALUES (?,?,?)`, first.SenderID, first.ClientMessageID, originalBytes); err != nil {
		t.Fatal(err)
	}
	proposed := event.NewMessage("cleanup-race", "", "", now, retry)
	candidate, err := event.EncodeMessage(proposed)
	if err != nil {
		t.Fatal(err)
	}
	failures := make(chan error, 2)
	go func() {
		_, err := store.PruneStoredIdentities(ctx, 10)
		failures <- err
	}()
	go func() {
		raw, stored, err := store.ReserveIdentity(ctx, proposed, candidate)
		if err == nil {
			value, decodeErr := event.DecodeMessage(raw)
			if decodeErr != nil {
				err = decodeErr
			} else if !stored || value.Payload.MessageID != first.MessageID {
				err = fmt.Errorf("cleanup changed retry identity to %d", value.Payload.MessageID)
			}
		}
		failures <- err
	}()
	for range 2 {
		if err := <-failures; err != nil {
			t.Fatal(err)
		}
	}
}

func assertConcurrentOfflineCommitOrder(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO message_session_write_lock (session_id) VALUES (807) ON DUPLICATE KEY UPDATE session_id=session_id`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO message (message_id,sender_id,session_id,type,content,session_type) VALUES (840,806,807,1,'first transaction',0)`); err != nil {
		t.Fatal(err)
	}
	second, _ := messageService.NewSQLMessageStore(sqlx.NewSqlConnFromDB(db))
	done := make(chan error, 1)
	go func() {
		_, err := second.InsertIdempotent(ctx, event.MessagePayload{MessageID: 830, ClientMessageID: "concurrent-late", SessionID: 807, SenderID: 806, ReceiverID: 808, MessageType: 1, Content: "second transaction", CreatedTime: time.Now().UTC()})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("second writer passed an uncommitted session lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	rows, err := db.QueryContext(ctx, `SELECT message_id FROM message WHERE session_id=807 ORDER BY offline_sequence`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for _, expected := range []int64{840, 830} {
		var actual int64
		if !rows.Next() {
			t.Fatal("missing concurrent writer message")
		}
		if err := rows.Scan(&actual); err != nil || actual != expected {
			t.Fatalf("message=%d want=%d err=%v", actual, expected, err)
		}
	}
}

func assertOfflineSequence(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	conn := sqlx.NewSqlConnFromDB(db)
	writerA, _ := messageService.NewSQLMessageStore(conn)
	writerB, _ := messageService.NewSQLMessageStore(conn)
	repository, _ := offline.NewSQLRepository(conn)
	service, _ := offline.NewService(repository, offline.CacheFallback{})
	if _, err := db.ExecContext(ctx, `INSERT INTO user_session (user_id,session_id,role) VALUES (804,805,0)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	newer := event.MessagePayload{MessageID: 820, ClientMessageID: "newer-id", SessionID: 805, SenderID: 803, ReceiverID: 804, MessageType: 1, Content: "persisted first", CreatedTime: now}
	older := newer
	older.MessageID, older.ClientMessageID, older.CreatedTime = 810, "older-id", now.Add(-time.Millisecond)
	if _, err := writerA.InsertIdempotent(ctx, newer); err != nil {
		t.Fatal(err)
	}
	page, _, err := service.Pull(ctx, 804, 805, 1)
	if err != nil || len(page) != 1 || page[0].MessageId != 820 {
		t.Fatalf("first page=%v err=%v", page, err)
	}
	if got, err := service.ACK(ctx, 804, 805, 820); err != nil || got != 820 {
		t.Fatalf("first ACK=%d err=%v", got, err)
	}
	if _, err := writerB.InsertIdempotent(ctx, older); err != nil {
		t.Fatal(err)
	}
	page, ack, err := service.Pull(ctx, 804, 805, 1)
	if err != nil || ack != 820 || len(page) != 1 || page[0].MessageId != 810 {
		t.Fatalf("late page=%v ack=%d err=%v", page, ack, err)
	}
	for _, id := range []int64{810, 820} {
		if got, err := service.ACK(ctx, 804, 805, id); err != nil || got != 810 {
			t.Fatalf("ACK for %d returned %d err=%v", id, got, err)
		}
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
	if _, err := db.ExecContext(ctx, `INSERT INTO message
(message_id,sender_id,session_id,type,content,session_type) VALUES (100,10,20,1,'older',0),(200,10,20,1,'newer',0)`); err != nil {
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
		"chat_attachment", "chat_state", "chat_revision", "chat_favorite", "chat_mention",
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
