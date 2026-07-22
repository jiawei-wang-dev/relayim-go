package redpacket

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
)

type ClaimFailure struct {
	ClaimID          string    `db:"claim_id"`
	RedPacketID      int64     `db:"red_packet_id"`
	ReceiverID       int64     `db:"receiver_id"`
	Amount           int64     `db:"amount"`
	ReceivedAt       time.Time `db:"received_at"`
	EventVersion     int64     `db:"event_version"`
	OriginalStreamID string    `db:"original_stream_id"`
	RetryReason      string    `db:"retry_reason"`
	RetryCount       int64     `db:"retry_count"`
}

func (f ClaimFailure) validate() error {
	if strings.TrimSpace(f.ClaimID) == "" || strings.TrimSpace(f.OriginalStreamID) == "" || strings.TrimSpace(f.RetryReason) == "" || f.RedPacketID <= 0 || f.ReceiverID <= 0 || f.Amount <= 0 || f.ReceivedAt.IsZero() || f.EventVersion != event.RedPacketEventVersion || f.RetryCount < 1 {
		return ErrInvalidRequest
	}
	return event.NewRedPacketClaimed(f.ClaimID, f.ReceivedAt, event.RedPacketClaimedPayload{ClaimID: f.ClaimID, RedPacketID: f.RedPacketID, ReceiverID: f.ReceiverID, Amount: f.Amount, ReceivedAt: f.ReceivedAt}).Validate()
}

type ClaimFailurePersister interface {
	SaveClaimFailure(context.Context, ClaimFailure) error
}

func (s *Store) SaveClaimFailure(ctx context.Context, failure ClaimFailure) error {
	if err := failure.validate(); err != nil {
		return err
	}
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		result, err := s.executor(tx).ExecCtx(tx, `INSERT IGNORE INTO red_packet_claim_failure(claim_id,red_packet_id,receiver_id,amount,received_at,event_version,original_stream_id,retry_reason,retry_count,status,replay_count,next_retry_at,created_time,updated_time) VALUES(?,?,?,?,?,?,?,?,?,0,0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`, failure.ClaimID, failure.RedPacketID, failure.ReceiverID, failure.Amount, failure.ReceivedAt.UTC(), failure.EventVersion, failure.OriginalStreamID, failure.RetryReason, failure.RetryCount)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 1 {
			return nil
		}
		var existing ClaimFailure
		if err = s.executor(tx).QueryRowCtx(tx, &existing, `SELECT claim_id,red_packet_id,receiver_id,amount,received_at,event_version,original_stream_id,retry_reason,retry_count FROM red_packet_claim_failure WHERE claim_id=? FOR UPDATE`, failure.ClaimID); err != nil {
			return err
		}
		if existing.ClaimID != failure.ClaimID || existing.RedPacketID != failure.RedPacketID || existing.ReceiverID != failure.ReceiverID || existing.Amount != failure.Amount || !existing.ReceivedAt.Equal(failure.ReceivedAt.UTC()) || existing.EventVersion != failure.EventVersion || existing.OriginalStreamID != failure.OriginalStreamID {
			return ErrSettlementConflict
		}
		_, err = s.executor(tx).ExecCtx(tx, `UPDATE red_packet_claim_failure SET retry_count=GREATEST(retry_count,?),retry_reason=?,updated_time=UTC_TIMESTAMP(3) WHERE claim_id=?`, failure.RetryCount, failure.RetryReason, failure.ClaimID)
		return err
	})
}

type ClaimFailureReplayStore interface {
	ClaimReplayFailures(context.Context, string, time.Time, time.Duration, int) ([]ClaimFailure, error)
	CompleteClaimReplay(context.Context, string, string) error
	RetryClaimReplay(context.Context, string, string, time.Time, string) error
}

func (s *Store) ClaimReplayFailures(ctx context.Context, owner string, now time.Time, ttl time.Duration, limit int) (rows []ClaimFailure, err error) {
	if strings.TrimSpace(owner) == "" || ttl <= 0 || limit < 1 || limit > 500 {
		return nil, ErrInvalidRequest
	}
	err = txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		if err := s.executor(tx).QueryRowsCtx(tx, &rows, `SELECT claim_id,red_packet_id,receiver_id,amount,received_at,event_version,original_stream_id,retry_reason,retry_count FROM red_packet_claim_failure WHERE status=0 AND next_retry_at<=? AND (locked_until IS NULL OR locked_until<?) ORDER BY claim_id LIMIT ? FOR UPDATE SKIP LOCKED`, now.UTC(), now.UTC(), limit); err != nil {
			return err
		}
		for _, row := range rows {
			if _, err := s.executor(tx).ExecCtx(tx, `UPDATE red_packet_claim_failure SET locked_by=?,locked_until=?,updated_time=UTC_TIMESTAMP(3) WHERE claim_id=? AND status=0`, owner, now.UTC().Add(ttl), row.ClaimID); err != nil {
				return err
			}
		}
		return nil
	})
	return rows, err
}

func (s *Store) CompleteClaimReplay(ctx context.Context, claimID, owner string) error {
	result, err := s.conn.ExecCtx(ctx, `UPDATE red_packet_claim_failure SET status=1,replay_count=replay_count+1,locked_by=NULL,locked_until=NULL,last_error=NULL,replayed_time=UTC_TIMESTAMP(3),updated_time=UTC_TIMESTAMP(3) WHERE claim_id=? AND status=0 AND locked_by=?`, claimID, owner)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrSettlementConflict
	}
	return nil
}

func (s *Store) RetryClaimReplay(ctx context.Context, claimID, owner string, next time.Time, code string) error {
	result, err := s.conn.ExecCtx(ctx, `UPDATE red_packet_claim_failure SET replay_count=replay_count+1,next_retry_at=?,last_error=?,locked_by=NULL,locked_until=NULL,updated_time=UTC_TIMESTAMP(3) WHERE claim_id=? AND status=0 AND locked_by=?`, next.UTC(), code, claimID, owner)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrSettlementConflict
	}
	return nil
}

type ClaimFailureReplayer struct {
	store              ClaimFailureReplayStore
	publisher          MessagePublisher
	owner              string
	interval, claimTTL time.Duration
	batchSize          int
	ready              atomic.Bool
	metrics            *relaymetrics.Metrics
}

func NewClaimFailureReplayer(store ClaimFailureReplayStore, publisher MessagePublisher, owner string, interval, claimTTL time.Duration, batchSize int, metric ...*relaymetrics.Metrics) (*ClaimFailureReplayer, error) {
	if store == nil || publisher == nil || strings.TrimSpace(owner) == "" || interval <= 0 || claimTTL <= interval || batchSize < 1 || batchSize > 500 {
		return nil, errors.New("invalid red packet claim failure replayer configuration")
	}
	r := &ClaimFailureReplayer{store: store, publisher: publisher, owner: owner, interval: interval, claimTTL: claimTTL, batchSize: batchSize}
	if len(metric) > 0 {
		r.metrics = metric[0]
	}
	return r, nil
}

func (r *ClaimFailureReplayer) Ready() bool { return r.ready.Load() }

func (r *ClaimFailureReplayer) Run(ctx context.Context) error {
	r.ready.Store(true)
	defer r.ready.Store(false)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			if err := r.runBatch(ctx); err != nil {
				return err
			}
			timer.Reset(r.interval)
		}
	}
}

func (r *ClaimFailureReplayer) runBatch(ctx context.Context) error {
	now := time.Now().UTC()
	rows, err := r.store.ClaimReplayFailures(ctx, r.owner, now, r.claimTTL, r.batchSize)
	if err != nil {
		if r.metrics != nil {
			r.metrics.RedPacketReplay("claim", "failed")
		}
		return fmt.Errorf("claim durable red packet failures: %w", err)
	}
	for _, row := range rows {
		if err = row.validate(); err != nil {
			return fmt.Errorf("invalid durable red packet claim %s: %w", row.ClaimID, err)
		}
		payload := event.RedPacketClaimedPayload{ClaimID: row.ClaimID, RedPacketID: row.RedPacketID, ReceiverID: row.ReceiverID, Amount: row.Amount, ReceivedAt: row.ReceivedAt.UTC()}
		claimed := event.NewRedPacketClaimed(row.ClaimID, row.ReceivedAt, payload)
		encoded, encodeErr := event.EncodeRedPacketClaimed(claimed)
		if encodeErr != nil {
			return encodeErr
		}
		if err = r.publisher.KPushBytes(ctx, event.RedPacketClaimedTopic, claimed.KafkaKey(), encoded); err != nil {
			if r.metrics != nil {
				r.metrics.RedPacketReplay("claim", "failed")
			}
			if retryErr := r.store.RetryClaimReplay(ctx, row.ClaimID, r.owner, now.Add(outboxBackoff(row.RetryCount)), "KAFKA_FAILED"); retryErr != nil {
				return errors.Join(err, retryErr)
			}
			continue
		}
		if err = r.store.CompleteClaimReplay(ctx, row.ClaimID, r.owner); err != nil {
			if r.metrics != nil {
				r.metrics.RedPacketReplay("claim", "failed")
			}
			return fmt.Errorf("complete durable red packet claim replay: %w", err)
		}
		if r.metrics != nil {
			r.metrics.RedPacketReplay("claim", "success")
		}
	}
	return nil
}
