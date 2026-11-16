package message

import (
	"context"
	"log/slog"
	"time"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
)

func (s *SQLMessageStore) MaintainIdentities(ctx context.Context, metrics *relaymetrics.Metrics) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		removed, err := s.PruneStoredIdentities(attempt, 500)
		if metrics != nil {
			metrics.IdentityCleanup(removed, err != nil)
		}
		if err == nil {
			stats, statsErr := s.IdentityStats(attempt)
			err = statsErr
			if err == nil && metrics != nil {
				metrics.ObserveIdentityInventory(stats.Rows, stats.Bytes, stats.OldestSeconds)
			}
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "message identity maintenance failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
