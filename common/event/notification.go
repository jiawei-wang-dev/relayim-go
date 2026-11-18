package event

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	NotificationEventType    = "relayim.notification.created"
	NotificationEventVersion = 1
	NotificationTopic        = "notification-topic"
	NotificationStoreGroup   = "relayim-notification-store-v1"
	NotificationRouteGroup   = "relayim-notification-route-v1"
)

var ErrInvalidNotificationEvent = errors.New("invalid RelayIM notification event")

type NotificationPayload struct {
	NotificationID int64     `json:"notificationId"`
	MessageID      string    `json:"messageId"`
	ReceiverID     int64     `json:"receiverId"`
	Type           int32     `json:"type"`
	Content        string    `json:"content"`
	CreatedTime    time.Time `json:"createdTime"`
}

type NotificationEvent Envelope[NotificationPayload]

// NotificationReminder asks a connected client to reconcile stored notifications.
type NotificationReminder struct {
	Type           string `json:"type"`
	NotificationID int64  `json:"notificationId"`
}

func NewNotification(eventID, traceID string, occurredAt time.Time, payload NotificationPayload) NotificationEvent {
	return NotificationEvent{EventID: eventID, EventType: NotificationEventType, Version: NotificationEventVersion, OccurredAt: occurredAt.UTC(), TraceID: traceID, Payload: payload}
}

func (event NotificationEvent) Validate() error {
	if strings.TrimSpace(event.EventID) == "" || event.EventType != NotificationEventType || event.Version != NotificationEventVersion || event.OccurredAt.IsZero() {
		return ErrInvalidNotificationEvent
	}
	if event.Payload.NotificationID <= 0 || strings.TrimSpace(event.Payload.MessageID) == "" || event.Payload.ReceiverID <= 0 || event.Payload.CreatedTime.IsZero() || !json.Valid([]byte(event.Payload.Content)) {
		return ErrInvalidNotificationEvent
	}
	return nil
}

func (event NotificationEvent) KafkaKey() string {
	return strconv.FormatInt(event.Payload.ReceiverID, 10)
}

func EncodeNotification(event NotificationEvent) ([]byte, error) {
	if err := event.Validate(); err != nil {
		return nil, err
	}
	value, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("encode RelayIM notification event: %w", err)
	}
	return value, nil
}

func DecodeNotification(value []byte) (NotificationEvent, error) {
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.DisallowUnknownFields()
	var event NotificationEvent
	if err := decoder.Decode(&event); err != nil {
		return NotificationEvent{}, fmt.Errorf("decode RelayIM notification event: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return NotificationEvent{}, fmt.Errorf("decode RelayIM notification event: trailing JSON value")
	}
	if err := event.Validate(); err != nil {
		return NotificationEvent{}, err
	}
	return event, nil
}
