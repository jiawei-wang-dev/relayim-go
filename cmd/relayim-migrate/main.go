package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/migrate"
)

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "relayim migration failed: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	directory := flag.String("dir", "migrations", "directory containing versioned .up.sql files")
	lockTimeout := flag.Duration("lock-timeout", 30*time.Second, "MySQL advisory lock timeout")
	flag.Parse()

	dsn := os.Getenv("RELAYIM_MYSQL_DSN")
	if dsn == "" {
		return errors.New("RELAYIM_MYSQL_DSN is required")
	}
	migrations, err := migrate.LoadDirectory(*directory)
	if err != nil {
		return err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("initialize MySQL driver: %w", err)
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := (migrate.Runner{DB: db, LockTimeout: *lockTimeout}).Up(ctx, migrations); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(os.Stdout, "RelayIM migrations are up to date (%d files)\n", len(migrations))
	return nil
}
