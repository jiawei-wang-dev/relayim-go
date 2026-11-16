package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Migration 8 contains MySQL DDL with implicit commits. Schema probes cover
// crashes between a successful DDL statement and its checkpoint. The cursor
// reset and its checkpoint commit in one transaction.
func applyOfflineSequence(ctx context.Context, conn *sql.Conn, migration Migration, statements []string) error {
	expectedSteps := 5
	if migration.Version == 9 {
		expectedSteps = 1
	}
	if len(statements) != expectedSteps {
		return errors.New("unexpected offline sequence migration layout")
	}
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS relayim_schema_migration_steps (
version BIGINT NOT NULL, step INT NOT NULL, checksum CHAR(64) NOT NULL,
PRIMARY KEY(version,step)) ENGINE=InnoDB`); err != nil {
		return err
	}
	for i, statement := range statements {
		step := i + 1
		var checksum string
		err := conn.QueryRowContext(ctx, "SELECT checksum FROM relayim_schema_migration_steps WHERE version=? AND step=?", migration.Version, step).Scan(&checksum)
		if err == nil {
			if checksum != migration.Checksum {
				return errors.New("offline migration changed after a partial application")
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if step == 4 && migration.Version == 8 {
			if err := resetOfflineCursor(ctx, conn, migration, step, statement); err != nil {
				return err
			}
			continue
		}
		probe := step
		if migration.Version == 9 {
			probe = 9
		}
		exists, err := offlineStepExists(ctx, conn, probe)
		if err != nil {
			return fmt.Errorf("inspect offline migration step %d: %w", step, err)
		}
		if !exists {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("apply offline migration step %d: %w", step, err)
			}
			verified, err := offlineStepExists(ctx, conn, probe)
			if err != nil {
				return err
			}
			if !verified {
				return errors.New("migration DDL did not create the expected schema")
			}
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO relayim_schema_migration_steps(version,step,checksum) VALUES (?,?,?)", migration.Version, step, migration.Checksum); err != nil {
			return err
		}
	}
	return nil
}

func resetOfflineCursor(ctx context.Context, conn *sql.Conn, migration Migration, step int, statement string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, statement); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO relayim_schema_migration_steps(version,step,checksum) VALUES (?,?,?)", migration.Version, step, migration.Checksum); err != nil {
		return err
	}
	return tx.Commit()
}

type columnSpec struct{ name, sqlType, nullable, extra string }

func offlineStepExists(ctx context.Context, conn *sql.Conn, step int) (bool, error) {
	table := "message"
	var columns []columnSpec
	switch step {
	case 1:
		columns = []columnSpec{{"offline_sequence", "bigint", "NO", "auto_increment"}}
	case 2:
		table = "message_session_write_lock"
		columns = []columnSpec{{"session_id", "bigint", "NO", ""}}
	case 3:
		table = "user_session"
		columns = []columnSpec{{"last_ack_offline_sequence", "bigint", "NO", ""}}
	case 5:
		table = "message_publish_identity"
		columns = []columnSpec{{"sender_id", "bigint", "NO", ""}, {"client_message_id", "varchar(64)", "NO", ""}, {"event_payload", "mediumblob", "NO", ""}}
	case 9:
		table = "message_publish_identity"
		columns = []columnSpec{{"created_time", "datetime(3)", "NO", "DEFAULT_GENERATED"}}
	default:
		return false, errors.New("unknown offline migration DDL step")
	}
	for i, column := range columns {
		var sqlType, nullable, extra string
		err := conn.QueryRowContext(ctx, `SELECT COLUMN_TYPE,IS_NULLABLE,EXTRA FROM information_schema.columns
WHERE table_schema=DATABASE() AND table_name=? AND column_name=?`, table, column.name).Scan(&sqlType, &nullable, &extra)
		if errors.Is(err, sql.ErrNoRows) && i == 0 {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if sqlType != column.sqlType || nullable != column.nullable || extra != column.extra {
			return false, fmt.Errorf("unexpected schema for %s.%s", table, column.name)
		}
	}
	if step == 1 {
		for _, index := range []struct {
			name, columns string
			nonUnique     int
		}{
			{"uk_message_offline_sequence", "offline_sequence", 0},
			{"idx_message_session_offline", "session_id,offline_sequence", 1},
		} {
			if err := verifyIndex(ctx, conn, table, index.name, index.columns, index.nonUnique); err != nil {
				return false, err
			}
		}
	}
	if step == 2 || step == 5 {
		key := "session_id"
		if step == 5 {
			key = "sender_id,client_message_id"
		}
		if err := verifyIndex(ctx, conn, table, "PRIMARY", key, 0); err != nil {
			return false, err
		}
	}
	if step == 9 {
		if err := verifyIndex(ctx, conn, table, "idx_publish_identity_created", "created_time", 1); err != nil {
			return false, err
		}
	}
	return true, nil
}

func verifyIndex(ctx context.Context, conn *sql.Conn, table, index, expected string, nonUnique int) error {
	var columns sql.NullString
	var actual sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX),MAX(NON_UNIQUE)
FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name=? AND index_name=?`, table, index).Scan(&columns, &actual); err != nil {
		return err
	}
	if columns.String != expected || !actual.Valid || actual.Int64 != int64(nonUnique) {
		return fmt.Errorf("unexpected index %s.%s", table, index)
	}
	return nil
}
