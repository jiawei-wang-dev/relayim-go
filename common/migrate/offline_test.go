package migrate

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestOfflineResetRollsBackIfCheckpointFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE user_session").WillReturnResult(sqlmock.NewResult(0, 20))
	mock.ExpectExec("INSERT INTO relayim_schema_migration_steps").WillReturnError(errors.New("checkpoint unavailable"))
	mock.ExpectRollback()
	err = resetOfflineCursor(context.Background(), conn, Migration{Version: 8, Checksum: "hash"}, 4, "UPDATE user_session SET last_ack_message_id=0")
	if err == nil {
		t.Fatal("reset succeeded without its checkpoint")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestOfflineMigrationResumesAfterEachDDLCheckpointGap(t *testing.T) {
	for _, crashedStep := range []int{1, 2, 3, 5} {
		t.Run(string(rune('0'+crashedStep)), func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			conn, err := db.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			mock.ExpectExec("CREATE TABLE IF NOT EXISTS relayim_schema_migration_steps").WillReturnResult(sqlmock.NewResult(0, 0))
			for step := 1; step <= 5; step++ {
				query := mock.ExpectQuery("SELECT checksum FROM relayim_schema_migration_steps").WithArgs(int64(8), step)
				if step != crashedStep {
					query.WillReturnRows(sqlmock.NewRows([]string{"checksum"}).AddRow("hash"))
					continue
				}
				query.WillReturnError(sql.ErrNoRows)
				expectOfflineSchema(mock, step)
				mock.ExpectExec("INSERT INTO relayim_schema_migration_steps").WithArgs(int64(8), step, "hash").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if err := applyOfflineSequence(context.Background(), conn, Migration{Version: 8, Checksum: "hash"}, []string{"DDL 1", "DDL 2", "DDL 3", "RESET", "DDL 5"}); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func expectOfflineSchema(mock sqlmock.Sqlmock, step int) {
	table := "message"
	columns := []columnSpec{{"offline_sequence", "bigint", "NO", "auto_increment"}}
	switch step {
	case 2:
		table = "message_session_write_lock"
		columns = []columnSpec{{"session_id", "bigint", "NO", ""}}
	case 3:
		table = "user_session"
		columns = []columnSpec{{"last_ack_offline_sequence", "bigint", "NO", ""}}
	case 5:
		table = "message_publish_identity"
		columns = []columnSpec{{"sender_id", "bigint", "NO", ""}, {"client_message_id", "varchar(64)", "NO", ""}, {"event_payload", "mediumblob", "NO", ""}}
	}
	for _, column := range columns {
		mock.ExpectQuery("SELECT COLUMN_TYPE,IS_NULLABLE,EXTRA").WithArgs(table, column.name).
			WillReturnRows(sqlmock.NewRows([]string{"COLUMN_TYPE", "IS_NULLABLE", "EXTRA"}).AddRow(column.sqlType, column.nullable, column.extra))
	}
	if step == 1 {
		mock.ExpectQuery("SELECT GROUP_CONCAT").WithArgs(table, "uk_message_offline_sequence").
			WillReturnRows(sqlmock.NewRows([]string{"columns", "non_unique"}).AddRow("offline_sequence", 0))
		mock.ExpectQuery("SELECT GROUP_CONCAT").WithArgs(table, "idx_message_session_offline").
			WillReturnRows(sqlmock.NewRows([]string{"columns", "non_unique"}).AddRow("session_id,offline_sequence", 1))
	}
	if step == 2 || step == 5 {
		key := "session_id"
		if step == 5 {
			key = "sender_id,client_message_id"
		}
		mock.ExpectQuery("SELECT GROUP_CONCAT").WithArgs(table, "PRIMARY").
			WillReturnRows(sqlmock.NewRows([]string{"columns", "non_unique"}).AddRow(key, 0))
	}
}
