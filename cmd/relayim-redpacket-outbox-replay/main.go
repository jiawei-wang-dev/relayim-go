package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/service/redpacket"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "red packet outbox replay failed:", err)
		os.Exit(1)
	}
}

func run() error {
	eventID := flag.Int64("event-id", 0, "terminal red packet outbox event ID")
	operator := flag.String("operator", "", "audited operator identifier")
	flag.Parse()
	if *eventID <= 0 || strings.TrimSpace(*operator) == "" {
		return errors.New("event-id and operator are required")
	}
	dsn := strings.TrimSpace(os.Getenv("RELAYIM_MYSQL_DSN"))
	if dsn == "" {
		return errors.New("RELAYIM_MYSQL_DSN is required")
	}
	worker, err := requiredNode("RELAYIM_REDPACKET_REPLAY_WORKER_ID")
	if err != nil {
		return err
	}
	datacenter, err := requiredNode("RELAYIM_REDPACKET_REPLAY_DATACENTER_ID")
	if err != nil {
		return err
	}
	ids, err := idgen.New(idgen.Config{WorkerID: worker, DataCenterID: datacenter})
	if err != nil {
		return err
	}
	store, err := redpacket.NewStore(sqlx.NewMysql(dsn), ids)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = store.ReplayTerminalOutbox(ctx, *eventID, strings.TrimSpace(*operator)); err != nil {
		return err
	}
	_, err = fmt.Fprintf(os.Stdout, "terminal red packet outbox %d queued for replay\n", *eventID)
	return err
}

func requiredNode(name string) (int64, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	var parsed int64
	if _, err := fmt.Sscan(value, &parsed); err != nil || parsed < 0 || parsed > 31 {
		return 0, fmt.Errorf("%s must be an integer from 0 to 31", name)
	}
	return parsed, nil
}
