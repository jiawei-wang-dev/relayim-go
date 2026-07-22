package redpacket

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type OutboxStore interface {
	ClaimOutbox(context.Context, string, time.Time, time.Duration, int) ([]generated.OutboxEvent, error)
	PublishOutbox(context.Context, int64, string) error
	RetryOutbox(context.Context, int64, string, time.Time, int, string) error
}
type MessagePublisher interface {
	KPushBytes(context.Context, string, string, []byte) error
}
type OutboxRunner struct {
	store              OutboxStore
	state              *RedisState
	publisher          MessagePublisher
	owner              string
	interval, claimTTL time.Duration
	maxRetries         int
	ready              atomic.Bool
	metrics            *relaymetrics.Metrics
}

func NewOutboxRunner(store OutboxStore, state *RedisState, publisher MessagePublisher, owner string, interval, claimTTL time.Duration, maxRetries int, metric ...*relaymetrics.Metrics) (*OutboxRunner, error) {
	if store == nil || state == nil || publisher == nil || owner == "" || interval <= 0 || claimTTL <= interval || maxRetries < 1 {
		return nil, errors.New("invalid red packet outbox runner configuration")
	}
	r := &OutboxRunner{store: store, state: state, publisher: publisher, owner: owner, interval: interval, claimTTL: claimTTL, maxRetries: maxRetries}
	if len(metric) > 0 {
		r.metrics = metric[0]
	}
	return r, nil
}
func (r *OutboxRunner) Ready() bool { return r.ready.Load() }
func (r *OutboxRunner) Run(ctx context.Context) error {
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
func (r *OutboxRunner) runBatch(ctx context.Context) error {
	now := time.Now().UTC()
	rows, err := r.store.ClaimOutbox(ctx, r.owner, now, r.claimTTL, 100)
	if err != nil {
		if r.metrics != nil {
			r.metrics.OutboxPublish(event.RedPacketCreatedType, "failed")
		}
		return fmt.Errorf("claim red packet outbox: %w", err)
	}
	for _, row := range rows {
		var payload event.RedPacketOutboxPayload
		if err = json.Unmarshal(row.Payload, &payload); err != nil {
			if markErr := r.store.RetryOutbox(ctx, row.EventId, r.owner, now.Add(time.Hour), r.maxRetries, "INVALID_PAYLOAD"); markErr != nil {
				return errors.Join(err, markErr)
			}
			continue
		}
		if err = r.state.Initialize(ctx, payload.RedPacketID, payload.ExpiresTime, payload.Amounts); err != nil {
			if r.metrics != nil {
				r.metrics.OutboxPublish(event.RedPacketCreatedType, "failed")
			}
			if markErr := r.store.RetryOutbox(ctx, row.EventId, r.owner, now.Add(outboxBackoff(row.RetryCount)), r.maxRetries, "REDIS_INIT_FAILED"); markErr != nil {
				return errors.Join(err, markErr)
			}
			continue
		}
		encoded, encodeErr := event.EncodeMessage(payload.Message)
		if encodeErr != nil {
			if markErr := r.store.RetryOutbox(ctx, row.EventId, r.owner, now.Add(time.Hour), r.maxRetries, "INVALID_MESSAGE"); markErr != nil {
				return errors.Join(encodeErr, markErr)
			}
			continue
		}
		if err = r.publisher.KPushBytes(ctx, event.MessageTopic, payload.Message.KafkaKey(), encoded); err != nil {
			if r.metrics != nil {
				r.metrics.OutboxPublish(event.RedPacketCreatedType, "failed")
			}
			if markErr := r.store.RetryOutbox(ctx, row.EventId, r.owner, now.Add(outboxBackoff(row.RetryCount)), r.maxRetries, "KAFKA_FAILED"); markErr != nil {
				return errors.Join(err, markErr)
			}
			continue
		}
		if err = r.store.PublishOutbox(ctx, row.EventId, r.owner); err != nil {
			if r.metrics != nil {
				r.metrics.OutboxPublish(event.RedPacketCreatedType, "failed")
			}
			return fmt.Errorf("publish red packet outbox state: %w", err)
		}
		if r.metrics != nil {
			r.metrics.OutboxPublish(event.RedPacketCreatedType, "success")
		}
	}
	return nil
}

func outboxBackoff(retryCount int64) time.Duration {
	if retryCount < 0 {
		retryCount = 0
	}
	if retryCount > 6 {
		retryCount = 6
	}
	return time.Second * time.Duration(1<<retryCount)
}

func (s *Store) ClaimOutbox(ctx context.Context, owner string, now time.Time, ttl time.Duration, limit int) (rows []generated.OutboxEvent, err error) {
	err = txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		if err := s.executor(tx).QueryRowsCtx(tx, &rows, `SELECT event_id,aggregate_type,aggregate_id,event_type,event_version,payload,status,retry_count,next_retry_at,last_error,created_time,updated_time,published_time FROM outbox_event WHERE status=0 AND event_type=? AND next_retry_at<=? AND (locked_until IS NULL OR locked_until<?) ORDER BY event_id LIMIT ? FOR UPDATE SKIP LOCKED`, event.RedPacketCreatedType, now.UTC(), now.UTC(), limit); err != nil {
			return err
		}
		for _, row := range rows {
			if _, err := s.executor(tx).ExecCtx(tx, `UPDATE outbox_event SET locked_by=?,locked_until=?,updated_time=UTC_TIMESTAMP(3) WHERE event_id=? AND status=0`, owner, now.UTC().Add(ttl), row.EventId); err != nil {
				return err
			}
		}
		return nil
	})
	return rows, err
}
func (s *Store) PublishOutbox(ctx context.Context, id int64, owner string) error {
	result, err := s.conn.ExecCtx(ctx, `UPDATE outbox_event SET status=1,locked_by=NULL,locked_until=NULL,published_time=UTC_TIMESTAMP(3),last_error=NULL,updated_time=UTC_TIMESTAMP(3) WHERE event_id=? AND status=0 AND locked_by=?`, id, owner)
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
func (s *Store) RetryOutbox(ctx context.Context, id int64, owner string, next time.Time, maxRetries int, code string) error {
	result, err := s.conn.ExecCtx(ctx, `UPDATE outbox_event SET retry_count=retry_count+1,status=IF(retry_count+1>=?,2,0),next_retry_at=?,last_error=?,locked_by=NULL,locked_until=NULL,updated_time=UTC_TIMESTAMP(3) WHERE event_id=? AND status=0 AND locked_by=?`, maxRetries, next.UTC(), code, id, owner)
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

func (s *Store) ReplayTerminalOutbox(ctx context.Context, id int64, operator string) error {
	operator = strings.TrimSpace(operator)
	if id <= 0 || len(operator) < 3 || len(operator) > 64 {
		return ErrInvalidRequest
	}
	now := s.now().UTC()
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		var row struct {
			Status     int64          `db:"status"`
			RetryCount int64          `db:"retry_count"`
			LastError  sql.NullString `db:"last_error"`
			EventType  string         `db:"event_type"`
		}
		if err := s.executor(tx).QueryRowCtx(tx, &row, `SELECT status,retry_count,last_error,event_type FROM outbox_event WHERE event_id=? FOR UPDATE`, id); err != nil {
			return err
		}
		if row.Status != 2 || row.EventType != event.RedPacketCreatedType {
			return ErrOutboxNotTerminal
		}
		if _, err := s.executor(tx).ExecCtx(tx, `INSERT INTO red_packet_outbox_replay_audit(replay_id,event_id,requested_by,previous_retry_count,previous_error,created_time) VALUES(?,?,?,?,?,?)`, s.ids.NextID(), id, operator, row.RetryCount, row.LastError.String, now); err != nil {
			return err
		}
		result, err := s.executor(tx).ExecCtx(tx, `UPDATE outbox_event SET status=0,retry_count=0,next_retry_at=?,last_error=?,locked_by=NULL,locked_until=NULL,updated_time=? WHERE event_id=? AND status=2`, now, "REPLAY_REQUESTED", now, id)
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
	})
}
