package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type NotificationStore interface {
	InsertNotification(context.Context, event.NotificationPayload) (bool, error)
}
type NotificationStoreHandler struct {
	store   NotificationStore
	dlq     message.DeadLetterRecorder
	metrics *relaymetrics.Metrics
	routes  message.RouteResolver
	stream  message.DeliveryStream
}

// EnableOnlineReminder attaches an optional hint after durable notification storage.
// It is called at startup, before the consumer begins handling events.
func (h *NotificationStoreHandler) EnableOnlineReminder(routes message.RouteResolver, stream message.DeliveryStream) {
	h.routes, h.stream = routes, stream
}

func NewNotificationStoreHandler(store NotificationStore, dlq message.DeadLetterRecorder, metric ...*relaymetrics.Metrics) (*NotificationStoreHandler, error) {
	if store == nil || dlq == nil {
		return nil, errors.New("notification store handler dependencies are required")
	}
	h := &NotificationStoreHandler{store: store, dlq: dlq}
	if len(metric) > 0 {
		h.metrics = metric[0]
	}
	return h, nil
}
func (h *NotificationStoreHandler) Handle(ctx context.Context, payload []byte) error {
	notification, err := event.DecodeNotification(payload)
	if err != nil {
		err = h.dlq.Record(ctx, message.DeadLetter{Source: "notification-store", Topic: event.NotificationTopic, Group: event.NotificationStoreGroup, EventType: event.NotificationEventType, EventVersion: event.NotificationEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical notification event rejected", Payload: payload})
		if h.metrics != nil && err == nil {
			h.metrics.DeadLetter(event.NotificationEventType, "invalid_payload")
		}
		return err
	}
	if _, err = h.store.InsertNotification(ctx, notification.Payload); err != nil {
		return fmt.Errorf("store canonical notification: %w", err)
	}
	if h.routes != nil && h.stream != nil {
		h.remind(ctx, notification.Payload)
	}
	return nil
}

func (h *NotificationStoreHandler) remind(ctx context.Context, payload event.NotificationPayload) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	route, online, err := h.routes.Resolve(ctx, payload.ReceiverID)
	if err == nil && online {
		// Only a refresh hint, no notification content or chat ACK.
		wire, _ := json.Marshal(event.NotificationReminder{Type: "notification_new", NotificationID: payload.NotificationID})
		err = h.stream.Add(ctx, message.Delivery{MessageID: payload.NotificationID, UserID: payload.ReceiverID, NodeID: route.NodeID, ConnectionID: route.ConnectionID, EventJSON: string(wire)})
	}
	if err != nil {
		slog.WarnContext(ctx, "online notification hint unavailable", "notification_id", payload.NotificationID)
	}
}

type NotificationStoreConsumer = message.Consumer

func NewNotificationStoreConsumer(reader message.KafkaMessageReader, handler *NotificationStoreHandler, minBackoff, maxBackoff time.Duration) (*NotificationStoreConsumer, error) {
	return message.NewConsumer(reader, handler, minBackoff, maxBackoff)
}
