package migrate_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/migrate"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
)

func TestLoadDirectorySortsVersionedMigrations(t *testing.T) {
	directory := t.TempDir()
	testutil.NoError(t, os.WriteFile(filepath.Join(directory, "000002_second.up.sql"), []byte("SELECT 2;"), 0o600))
	testutil.NoError(t, os.WriteFile(filepath.Join(directory, "000001_first.up.sql"), []byte("SELECT 1;"), 0o600))
	testutil.NoError(t, os.WriteFile(filepath.Join(directory, "README.md"), []byte("ignored"), 0o600))

	migrations, err := migrate.LoadDirectory(directory)
	testutil.NoError(t, err)
	testutil.Equal(t, int64(1), migrations[0].Version)
	testutil.Equal(t, int64(2), migrations[1].Version)
}

func TestRunnerAppliesAndRecordsMigration(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	directory := t.TempDir()
	testutil.NoError(t, os.WriteFile(filepath.Join(directory, "000001_foundation.up.sql"), []byte("CREATE TABLE foundation(id BIGINT);"), 0o600))
	migrations, err := migrate.LoadDirectory(directory)
	testutil.NoError(t, err)

	mock.ExpectPing()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).WithArgs("relayim_schema_migrations", int64(2)).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectExec("CREATE TABLE IF NOT EXISTS relayim_schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT version, checksum FROM relayim_schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"version", "checksum"}))
	mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE foundation(id BIGINT)")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO relayim_schema_migrations(version, name, checksum) VALUES (?, ?, ?)")).
		WithArgs(int64(1), "foundation", migrations[0].Checksum).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs("relayim_schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))

	err = (migrate.Runner{DB: db, LockTimeout: 2 * time.Second}).Up(context.Background(), migrations)
	testutil.NoError(t, err)
	testutil.NoError(t, mock.ExpectationsWereMet())
}

func TestSplitStatementsPreservesSemicolonsInQuotedValues(t *testing.T) {
	statements, err := migrate.SplitStatements("INSERT INTO example(value) VALUES ('a;b'); CREATE TABLE `two` (`id` BIGINT);")
	testutil.NoError(t, err)
	testutil.Equal(t, 2, len(statements))
	testutil.Equal(t, "INSERT INTO example(value) VALUES ('a;b')", statements[0])
	testutil.Equal(t, "CREATE TABLE `two` (`id` BIGINT)", statements[1])
}
