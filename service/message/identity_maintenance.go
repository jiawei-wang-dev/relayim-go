package message

import (
	"context"
	"errors"
	"log/slog"
	"time"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
)

type IdentityMaintenanceConfig struct {
	Interval, StatsInterval, Budget time.Duration
	BatchSize, MaxBatches           int
}

func DefaultIdentityMaintenanceConfig() IdentityMaintenanceConfig {
	return IdentityMaintenanceConfig{Interval: 5 * time.Second, StatsInterval: 10 * time.Minute, Budget: 2 * time.Second, BatchSize: 500, MaxBatches: 20}
}

func (c IdentityMaintenanceConfig) Validate() error {
	if c.Interval < time.Second || c.StatsInterval < time.Minute || c.Budget <= 0 || c.Budget > 30*time.Second || c.BatchSize < 1 || c.BatchSize > 1000 || c.MaxBatches < 1 || c.MaxBatches > 100 {
		return errors.New("invalid identity maintenance configuration")
	}
	return nil
}

type identityPruner interface {
	PruneStoredIdentities(context.Context, int) (int64, error)
}

func cleanIdentityRound(ctx context.Context, store identityPruner, config IdentityMaintenanceConfig) (int64, error) {
	var total int64
	for batch := 0; batch < config.MaxBatches; batch++ {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := store.PruneStoredIdentities(ctx, config.BatchSize)
		total += n
		if err != nil {
			return total, err
		}
		if n < int64(config.BatchSize) {
			break
		}
	}
	return total, nil
}

func (s *SQLMessageStore) MaintainIdentities(ctx context.Context, metrics *relaymetrics.Metrics, options ...IdentityMaintenanceConfig) {
	config := DefaultIdentityMaintenanceConfig()
	if len(options) > 0 {
		config = options[0]
	}
	if config.Validate() != nil {
		return
	}
	ticker := time.NewTicker(config.Interval)
	defer ticker.Stop()
	nextStats := time.Now()
	for {
		attempt, cancel := context.WithTimeout(ctx, config.Budget)
		removed, err := cleanIdentityRound(attempt, s, config)
		cancel()
		if metrics != nil {
			metrics.IdentityCleanup(removed, err != nil)
		}
		// Exact inventory SUM is deliberately low-frequency and independently
		// bounded, never part of request handling or every cleanup tick.
		if !time.Now().Before(nextStats) {
			statsCtx, statsCancel := context.WithTimeout(ctx, 5*time.Second)
			stats, statsErr := s.IdentityStats(statsCtx)
			statsCancel()
			if statsErr != nil {
				err = statsErr
			}
			if statsErr == nil && metrics != nil {
				metrics.ObserveIdentityInventory(stats.Rows, stats.Bytes, stats.OldestSeconds)
			}
			nextStats = time.Now().Add(config.StatsInterval)
		}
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
