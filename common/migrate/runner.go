package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const advisoryLockName = "relayim_schema_migrations"

var migrationName = regexp.MustCompile(`^(\d{6})_([a-z0-9_]+)\.up\.sql$`)

type Migration struct {
	Version  int64
	Name     string
	Path     string
	SQL      string
	Checksum string
}

func LoadDirectory(directory string) ([]Migration, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("read migration directory: %w", err)
	}
	versions := make(map[int64]string)
	migrations := make([]Migration, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		matches := migrationName.FindStringSubmatch(entry.Name())
		if matches == nil {
			continue
		}
		version, err := strconv.ParseInt(matches[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse migration version %q: %w", matches[1], err)
		}
		if previous, exists := versions[version]; exists {
			return nil, fmt.Errorf("migration version %06d is duplicated by %q and %q", version, previous, entry.Name())
		}
		path := filepath.Join(directory, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}
		statement := strings.TrimSpace(string(content))
		if statement == "" {
			return nil, fmt.Errorf("migration %q is empty", entry.Name())
		}
		digest := sha256.Sum256(content)
		migrations = append(migrations, Migration{
			Version:  version,
			Name:     matches[2],
			Path:     path,
			SQL:      statement,
			Checksum: hex.EncodeToString(digest[:]),
		})
		versions[version] = entry.Name()
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	return migrations, nil
}

type Runner struct {
	DB          *sql.DB
	LockTimeout time.Duration
}

type migrationConnection interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r Runner) Up(ctx context.Context, migrations []Migration) (runErr error) {
	if ctx == nil {
		return errors.New("run migrations: context is nil")
	}
	if r.DB == nil {
		return errors.New("run migrations: database is nil")
	}
	if r.LockTimeout <= 0 {
		return errors.New("run migrations: lock timeout must be positive")
	}
	conn, err := r.DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserve migration database connection: %w", err)
	}
	defer conn.Close()
	if err := conn.PingContext(ctx); err != nil {
		return fmt.Errorf("initialize migration database connection: %w", err)
	}
	locked, err := acquireLock(ctx, conn, r.LockTimeout)
	if err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("acquire migration lock %q: timed out", advisoryLockName)
	}
	defer func() {
		releaseContext, cancel := context.WithTimeout(context.Background(), r.LockTimeout)
		defer cancel()
		releaseErr := releaseLock(releaseContext, conn)
		runErr = errors.Join(runErr, releaseErr)
	}()

	if _, err := conn.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS relayim_schema_migrations (
    version BIGINT NOT NULL,
    name VARCHAR(128) NOT NULL,
    checksum CHAR(64) NOT NULL,
    applied_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}

	applied, err := loadApplied(ctx, conn)
	if err != nil {
		return err
	}
	for _, migration := range migrations {
		if checksum, exists := applied[migration.Version]; exists {
			if checksum != migration.Checksum {
				return fmt.Errorf("migration %06d checksum changed after application", migration.Version)
			}
			continue
		}
		statements, err := SplitStatements(migration.SQL)
		if err != nil {
			return fmt.Errorf("parse migration %06d_%s: %w", migration.Version, migration.Name, err)
		}
		if (migration.Version == 8 && migration.Name == "offline_sequence") ||
			(migration.Version == 9 && migration.Name == "identity_retention") ||
			(migration.Version == 11 && migration.Name == "chat_integrity") {
			if err := applyCheckpointed(ctx, conn, migration, statements); err != nil {
				return err
			}
		} else {
			for index, statement := range statements {
				if _, err := conn.ExecContext(ctx, statement); err != nil {
					return fmt.Errorf("apply migration %06d_%s statement %d: %w", migration.Version, migration.Name, index+1, err)
				}
			}
		}
		if _, err := conn.ExecContext(ctx,
			"INSERT INTO relayim_schema_migrations(version, name, checksum) VALUES (?, ?, ?)",
			migration.Version, migration.Name, migration.Checksum,
		); err != nil {
			return fmt.Errorf("record migration %06d_%s: %w", migration.Version, migration.Name, err)
		}
	}
	return nil
}

// SplitStatements separates ordinary MySQL DDL without enabling the driver's
// multiStatements option. Stored routines and DELIMITER directives are outside
// the RelayIM migration contract.
func SplitStatements(source string) ([]string, error) {
	var statements []string
	var current strings.Builder
	var quote rune
	escaped := false

	flush := func() {
		statement := strings.TrimSpace(current.String())
		if statement != "" {
			statements = append(statements, statement)
		}
		current.Reset()
	}

	for _, char := range source {
		if escaped {
			current.WriteRune(char)
			escaped = false
			continue
		}
		if quote != 0 {
			current.WriteRune(char)
			if char == '\\' && quote != '`' {
				escaped = true
				continue
			}
			if char == quote {
				quote = 0
			}
			continue
		}
		switch char {
		case '\'', '"', '`':
			quote = char
			current.WriteRune(char)
		case ';':
			flush()
		default:
			current.WriteRune(char)
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unterminated quoted value")
	}
	flush()
	if len(statements) == 0 {
		return nil, errors.New("migration contains no statements")
	}
	return statements, nil
}

func acquireLock(ctx context.Context, db migrationConnection, timeout time.Duration) (bool, error) {
	var locked sql.NullInt64
	seconds := int64(timeout.Round(time.Second) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	if err := db.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", advisoryLockName, seconds).Scan(&locked); err != nil {
		return false, fmt.Errorf("acquire migration lock %q: %w", advisoryLockName, err)
	}
	return locked.Valid && locked.Int64 == 1, nil
}

func releaseLock(ctx context.Context, db migrationConnection) error {
	var released sql.NullInt64
	if err := db.QueryRowContext(ctx, "SELECT RELEASE_LOCK(?)", advisoryLockName).Scan(&released); err != nil {
		return fmt.Errorf("release migration lock %q: %w", advisoryLockName, err)
	}
	if !released.Valid || released.Int64 != 1 {
		return fmt.Errorf("release migration lock %q: lock was not owned", advisoryLockName)
	}
	return nil
}

func loadApplied(ctx context.Context, db migrationConnection) (map[int64]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT version, checksum FROM relayim_schema_migrations ORDER BY version")
	if err != nil {
		return nil, fmt.Errorf("load applied migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[int64]string)
	for rows.Next() {
		var version int64
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return nil, fmt.Errorf("scan applied migration: %w", err)
		}
		applied[version] = checksum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate applied migrations: %w", err)
	}
	return applied, nil
}
