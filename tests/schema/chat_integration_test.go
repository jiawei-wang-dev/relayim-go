package schema_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/migrate"
)

// Simulate committed statements followed by process death before the ledger
// update. All tables and data below live in a freshly created disposable DB.
func TestMySQLChatResumePreservesLinksAndPositions(t *testing.T) {
	dsn := os.Getenv("RELAYIM_TEST_MYSQL_ADMIN_DSN")
	if dsn == "" {
		t.Skip("RELAYIM_TEST_MYSQL_ADMIN_DSN is not set")
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.DBName, config.ParseTime, config.Loc = "", true, time.UTC
	admin, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := admin.Close(); err != nil {
			t.Errorf("close admin database: %v", err)
		}
	}()
	migrations, err := migrate.LoadDirectory(repositoryPath(t, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	statements, err := migrate.SplitStatements(migrations[10].SQL)
	if err != nil || len(statements) != 6 {
		t.Fatalf("chat migration statement count %d: %v", len(statements), err)
	}
	for prefix := 0; prefix <= len(statements); prefix++ {
		t.Run(fmt.Sprintf("after_statement_%d", prefix), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			name := fmt.Sprintf("relayim_chat_resume_%d_%d", os.Getpid(), prefix)
			if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+name+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
				t.Fatal(err)
			}
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
				defer stop()
				if _, err := admin.ExecContext(cleanup, "DROP DATABASE `"+name+"`"); err != nil {
					t.Errorf("clean test database: %v", err)
				}
			}()
			target := *config
			target.DBName = name
			db, err := sql.Open("mysql", target.FormatDSN())
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					t.Errorf("close fixture database: %v", err)
				}
			}()
			runner := migrate.Runner{DB: db, LockTimeout: 5 * time.Second}
			if err := runner.Up(ctx, migrations[:10]); err != nil {
				t.Fatal(err)
			}
			fixtures := []string{
				`INSERT INTO user(user_id,password,nickname) VALUES(1,'unused','test')`,
				`INSERT INTO session(session_id,name,type) VALUES(2,'test',1)`,
				`INSERT INTO user_session(user_id,session_id,role,last_ack_message_id,last_ack_offline_sequence,last_read_message_id,last_read_message_created_time) VALUES(1,2,0,3,71,4,'2026-01-02 00:00:00')`,
				`INSERT INTO message(message_id,sender_id,session_id,client_message_id,type,content,session_type,offline_sequence) VALUES(3,1,2,'a',4,JSON_OBJECT('file',JSON_OBJECT('id',REPEAT('a',32))),1,71),(4,1,2,'b',1,'unchanged',1,72)`,
				`INSERT INTO chat_attachment(file_id,sender_id,session_id,client_message_id,file_name,byte_size,media_type,digest) VALUES(REPEAT('a',32),1,2,'a','demo.txt',1,'application/octet-stream',REPEAT('b',64))`,
				`INSERT INTO chat_favorite(user_id,message_id) VALUES(1,3)`,
				`INSERT INTO chat_mention(user_id,message_id) VALUES(1,4)`,
			}
			for _, query := range append(fixtures, statements[:prefix]...) {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := runner.Up(ctx, migrations); err != nil {
					t.Fatal(err)
				}
			}
			var ok bool
			err = db.QueryRowContext(ctx, `SELECT
				(SELECT COUNT(*) FROM relayim_schema_migration_steps WHERE version=11)=6 AND
				EXISTS(SELECT 1 FROM chat_attachment WHERE message_id=3 AND ready_at IS NOT NULL) AND
				EXISTS(SELECT 1 FROM chat_favorite WHERE user_id=1 AND message_id=3 AND active_link=1) AND
				EXISTS(SELECT 1 FROM chat_mention WHERE user_id=1 AND message_id=4 AND active_link=1) AND
				EXISTS(SELECT 1 FROM user_session WHERE user_id=1 AND session_id=2 AND last_ack_message_id=3 AND
				 last_ack_offline_sequence=71 AND last_read_message_id=4 AND last_read_message_created_time='2026-01-02 00:00:00')`).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("lost data or incomplete checkpoint: %v", err)
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO chat_favorite(user_id,message_id) VALUES(1,3)"); err == nil {
				t.Fatal("duplicate live favorite inserted")
			}
			if _, err := db.ExecContext(ctx, "UPDATE chat_favorite SET deleted_at=UTC_TIMESTAMP(3) WHERE user_id=1 AND message_id=3"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO chat_favorite(user_id,message_id) VALUES(1,3)"); err != nil {
				t.Fatal("archived favorite blocked re-save")
			}
		})
	}
}
