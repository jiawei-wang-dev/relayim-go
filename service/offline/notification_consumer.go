package offline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type NotificationStore interface {
	InsertNotification(context.Context, event.NotificationPayload) (bool, error)
}
type NotificationStoreHandler struct {
	store NotificationStore
	dlq   message.DeadLetterRecorder
}

func NewNotificationStoreHandler(store NotificationStore, dlq message.DeadLetterRecorder) (*NotificationStoreHandler, error) {
	if store == nil || dlq == nil {
		return nil, errors.New("notification store handler dependencies are required")
	}
	return &NotificationStoreHandler{store: store, dlq: dlq}, nil
}
func (h *NotificationStoreHandler) Handle(ctx context.Context, payload []byte) error {
	notification, err := event.DecodeNotification(payload)
	if err != nil {
		return h.dlq.Record(ctx, message.DeadLetter{Source: "notification-store", Topic: event.NotificationTopic, Group: event.NotificationStoreGroup, EventType: event.NotificationEventType, EventVersion: event.NotificationEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical notification event rejected", Payload: payload})
	}
	if _, err = h.store.InsertNotification(ctx, notification.Payload); err != nil {
		return fmt.Errorf("store canonical notification: %w", err)
	}
	return nil
}

type NotificationStoreConsumer = message.Consumer

func NewNotificationStoreConsumer(reader message.KafkaMessageReader, handler *NotificationStoreHandler, minBackoff, maxBackoff time.Duration) (*NotificationStoreConsumer, error) {
	return message.NewConsumer(reader, handler, minBackoff, maxBackoff)
}
