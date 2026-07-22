package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	commonkafka "github.com/jiawei-wang-dev/relayim-go/common/kafka"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type NotificationOutboxStore interface {
	PendingNotifications(context.Context, int) ([]generated.OutboxEvent, error)
	MarkOutboxPublished(context.Context, int64) error
	MarkOutboxRetry(context.Context, int64, time.Time, string) error
}
type CanonicalPublisher interface {
	KPushBytes(context.Context, string, string, []byte) error
}
type NotificationOutboxRunner struct {
	store     NotificationOutboxStore
	publisher CanonicalPublisher
	interval  time.Duration
	ready     atomic.Bool
	metrics   *relaymetrics.Metrics
}

func NewNotificationOutboxRunner(store NotificationOutboxStore, publisher CanonicalPublisher, interval time.Duration, metric ...*relaymetrics.Metrics) (*NotificationOutboxRunner, error) {
	if store == nil || publisher == nil || interval <= 0 {
		return nil, errors.New("notification outbox dependencies are required")
	}
	r := &NotificationOutboxRunner{store: store, publisher: publisher, interval: interval}
	if len(metric) > 0 {
		r.metrics = metric[0]
	}
	return r, nil
}
func (r *NotificationOutboxRunner) Ready() bool { return r.ready.Load() }
func (r *NotificationOutboxRunner) Run(ctx context.Context) error {
	r.ready.Store(true)
	defer r.ready.Store(false)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			if err := r.publishBatch(ctx); err != nil {
				return err
			}
			timer.Reset(r.interval)
		}
	}
}
func (r *NotificationOutboxRunner) publishBatch(ctx context.Context) error {
	rows, err := r.store.PendingNotifications(ctx, 100)
	if err != nil {
		if r.metrics != nil {
			r.metrics.OutboxPublish(event.NotificationEventType, "failed")
		}
		return fmt.Errorf("load notification outbox: %w", err)
	}
	for _, row := range rows {
		var payload struct {
			NotificationID int64           `json:"notificationId"`
			MessageID      string          `json:"messageId"`
			ReceiverID     int64           `json:"receiverId"`
			Type           int32           `json:"type"`
			Content        json.RawMessage `json:"content"`
		}
		if err = json.Unmarshal(row.Payload, &payload); err != nil {
			if markErr := r.store.MarkOutboxRetry(ctx, row.EventId, time.Now().UTC().Add(time.Hour), "INVALID_PAYLOAD"); markErr != nil {
				return errors.Join(err, markErr)
			}
			continue
		}
		notification := event.NewNotification(strconv.FormatInt(row.EventId, 10), "", row.CreatedTime, event.NotificationPayload{NotificationID: payload.NotificationID, MessageID: payload.MessageID, ReceiverID: payload.ReceiverID, Type: payload.Type, Content: string(payload.Content), CreatedTime: row.CreatedTime})
		encoded, encodeErr := event.EncodeNotification(notification)
		if encodeErr != nil {
			if markErr := r.store.MarkOutboxRetry(ctx, row.EventId, time.Now().UTC().Add(time.Hour), "INVALID_PAYLOAD"); markErr != nil {
				return errors.Join(encodeErr, markErr)
			}
			continue
		}
		if err = r.publisher.KPushBytes(ctx, event.NotificationTopic, notification.KafkaKey(), encoded); err != nil {
			if r.metrics != nil {
				r.metrics.OutboxPublish(event.NotificationEventType, "failed")
			}
			if markErr := r.store.MarkOutboxRetry(ctx, row.EventId, time.Now().UTC().Add(time.Second), "PUBLISH_FAILED"); markErr != nil {
				return errors.Join(err, markErr)
			}
			continue
		}
		if err = r.store.MarkOutboxPublished(ctx, row.EventId); err != nil {
			if r.metrics != nil {
				r.metrics.OutboxPublish(event.NotificationEventType, "failed")
			}
			return fmt.Errorf("mark notification outbox published: %w", err)
		}
		if r.metrics != nil {
			r.metrics.OutboxPublish(event.NotificationEventType, "success")
		}
	}
	return nil
}
func (r *SQLRepository) PendingNotifications(ctx context.Context, limit int) ([]generated.OutboxEvent, error) {
	if limit < 1 || limit > 200 {
		return nil, ErrInvalidCursor
	}
	var rows []generated.OutboxEvent
	err := r.conn.QueryRowsCtx(ctx, &rows, `SELECT event_id,aggregate_type,aggregate_id,event_type,event_version,payload,status,retry_count,next_retry_at,last_error,created_time,updated_time,published_time FROM outbox_event WHERE status=0 AND event_type=? AND next_retry_at<=UTC_TIMESTAMP(3) ORDER BY event_id LIMIT ?`, event.NotificationEventType, limit)
	return rows, err
}
func (r *SQLRepository) MarkOutboxPublished(ctx context.Context, id int64) error {
	_, err := r.conn.ExecCtx(ctx, `UPDATE outbox_event SET status=1,published_time=UTC_TIMESTAMP(3),last_error=NULL,updated_time=UTC_TIMESTAMP(3) WHERE event_id=? AND status=0`, id)
	return err
}
func (r *SQLRepository) MarkOutboxRetry(ctx context.Context, id int64, next time.Time, code string) error {
	_, err := r.conn.ExecCtx(ctx, `UPDATE outbox_event SET retry_count=retry_count+1,next_retry_at=?,last_error=?,updated_time=UTC_TIMESTAMP(3) WHERE event_id=? AND status=0`, next.UTC(), code, id)
	return err
}

var _ CanonicalPublisher = (*commonkafka.PusherManager)(nil)
