package metrics

import (
	"context"
	"fmt"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	redis "github.com/redis/go-redis/v9"
)

type SQLQueryer interface {
	QueryRowsCtx(context.Context, any, string, ...any) error
}

type StreamGroup struct{ Stream, Group string }

// RunSQLStateCollector periodically reads durable state. Collection is
// read-only, bounded by a timeout, and never controls service readiness.
func RunSQLStateCollector(ctx context.Context, metric *Metrics, db SQLQueryer, interval time.Duration, logger *logsafe.Logger) {
	runPoller(ctx, interval, logger, metric.service, "mysql_state_collector", func(poll context.Context) error {
		for _, eventType := range []string{"relayim.notification.created", "relayim.redpacket.created"} {
			for _, status := range []string{"pending", "processing", "terminal_failed"} {
				metric.SetOutbox(eventType, status, 0)
			}
		}
		var outbox []struct {
			EventType string `db:"event_type"`
			Status    string `db:"status"`
			Count     int64  `db:"count"`
		}
		// Group the derived label, not the raw status column: the latter is
		// ambiguous and fails MySQL ONLY_FULL_GROUP_BY when leases are present.
		query := `SELECT event_type,state_label AS status,COUNT(*) count FROM (SELECT event_type,CASE WHEN status=2 THEN 'terminal_failed' WHEN status=0 AND locked_by IS NOT NULL AND locked_until>UTC_TIMESTAMP(3) THEN 'processing' ELSE 'pending' END AS state_label FROM outbox_event WHERE status IN (0,2)) AS states GROUP BY event_type,state_label`
		if err := db.QueryRowsCtx(poll, &outbox, query); err != nil {
			return fmt.Errorf("collect outbox state: %w", err)
		}
		for _, row := range outbox {
			metric.SetOutbox(row.EventType, row.Status, float64(row.Count))
		}
		for _, eventType := range []string{"relayim.message.accepted", "relayim.notification.created", "relayim.redpacket.claimed"} {
			metric.SetDeadLetters(eventType, 0)
		}
		var dead []struct {
			EventType string `db:"event_type"`
			Count     int64  `db:"count"`
		}
		if err := db.QueryRowsCtx(poll, &dead, `SELECT event_type,COUNT(*) count FROM dead_letter_event GROUP BY event_type`); err != nil {
			return fmt.Errorf("collect dead-letter state: %w", err)
		}
		for _, row := range dead {
			metric.SetDeadLetters(row.EventType, float64(row.Count))
		}
		return nil
	})
}

// RunStreamPendingCollector uses XPENDING summary at a fixed interval; it is
// never executed synchronously from a request or message handler.
func RunStreamPendingCollector(ctx context.Context, metric *Metrics, client redis.UniversalClient, groups []StreamGroup, interval time.Duration, logger *logsafe.Logger) {
	runPoller(ctx, interval, logger, metric.service, "redis_stream_collector", func(poll context.Context) error {
		for _, group := range groups {
			pending, err := client.XPending(poll, group.Stream, group.Group).Result()
			if err != nil {
				return fmt.Errorf("collect stream pending %s: %w", group.Stream, err)
			}
			metric.SetStreamPending(group.Stream, group.Group, float64(pending.Count))
		}
		return nil
	})
}

func runPoller(ctx context.Context, interval time.Duration, logger *logsafe.Logger, service, component string, collect func(context.Context) error) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		collectOnce := func() {
			poll, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := collect(poll)
			cancel()
			if err != nil && logger != nil {
				logger.Error(ctx, "metrics collection failed", logsafe.Field{Key: "service", Value: service}, logsafe.Field{Key: "component", Value: component}, logsafe.Field{Key: "operation", Value: "collect"}, logsafe.Field{Key: "result", Value: "failed"}, logsafe.Field{Key: "reason", Value: "internal"}, logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
			}
		}
		collectOnce()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				collectOnce()
			}
		}
	}()
}
