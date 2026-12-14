package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// MySQL implicitly commits DDL. Verify a completed ALTER before recording
// a missing checkpoint. Data changes and their checkpoints commit together.
func applyCheckpointed(ctx context.Context, conn *sql.Conn, migration Migration, statements []string) error {
	var expectedSteps, dataStep int
	check := offlineStepExists
	switch migration.Version {
	case 8:
		expectedSteps, dataStep = 5, 4
	case 9:
		expectedSteps = 1
	case 11:
		expectedSteps, dataStep = 6, 2
		check = chatStepExists
	default:
		return errors.New("unsupported checkpointed migration")
	}
	if len(statements) != expectedSteps {
		return errors.New("unexpected checkpointed migration layout")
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
				return errors.New("migration changed after a partial application")
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if step == dataStep {
			if err := commitDataStep(ctx, conn, migration, step, statement); err != nil {
				return err
			}
			continue
		}
		probe := step
		if migration.Version == 9 {
			probe = 9
		}
		exists, err := check(ctx, conn, probe)
		if err != nil {
			return fmt.Errorf("inspect migration %06d step %d: %w", migration.Version, step, err)
		}
		if !exists {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("apply migration %06d step %d: %w", migration.Version, step, err)
			}
			verified, err := check(ctx, conn, probe)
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

func commitDataStep(ctx context.Context, conn *sql.Conn, migration Migration, step int, statement string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, statement); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO relayim_schema_migration_steps(version,step,checksum) VALUES (?,?,?)", migration.Version, step, migration.Checksum); err != nil {
		return err
	}
	return tx.Commit()
}
