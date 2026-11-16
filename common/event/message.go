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

	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
)

const (
	MessageEventType    = "relayim.message.accepted"
	MessageEventVersion = 1
	MessageTopic        = "message-topic"
	StoreConsumerGroup  = "relayim-message-store-v1"
	RouteConsumerGroup  = "relayim-message-route-v1"
)

var (
	ErrInvalidMessageEvent     = errors.New("invalid RelayIM message event")
	ErrUnsupportedEventVersion = errors.New("unsupported RelayIM event version")
)

type Envelope[T any] struct {
	EventID    string    `json:"eventId"`
	EventType  string    `json:"eventType"`
	Version    int       `json:"version"`
	OccurredAt time.Time `json:"occurredAt"`
	TraceID    string    `json:"traceId,omitempty"`
	RequestID  string    `json:"requestId,omitempty"`
	Payload    T         `json:"payload"`
}

type MessagePayload struct {
	MessageID       int64             `json:"messageId"`
	ClientMessageID string            `json:"clientMessageId,omitempty"`
	SessionID       int64             `json:"sessionId"`
	SessionType     int32             `json:"sessionType"`
	SenderID        int64             `json:"senderId"`
	ReceiverID      int64             `json:"receiverId,omitempty"`
	MessageType     int32             `json:"messageType"`
	Content         string            `json:"content"`
	ReplyMessageID  int64             `json:"replyMessageId,omitempty"`
	CreatedTime     time.Time         `json:"createdTime"`
	Extensions      map[string]string `json:"extensions,omitempty"`
}

type MessageEvent Envelope[MessagePayload]

func NewMessage(eventID, traceID, requestID string, occurredAt time.Time, payload MessagePayload) MessageEvent {
	return MessageEvent{EventID: eventID, EventType: MessageEventType, Version: MessageEventVersion, OccurredAt: occurredAt.UTC(), TraceID: traceID, RequestID: requestID, Payload: payload}
}

func (event MessageEvent) Validate() error {
	if strings.TrimSpace(event.EventID) == "" || event.EventType != MessageEventType {
		return fmt.Errorf("%w: event identity is missing", ErrInvalidMessageEvent)
	}
	if event.Version != MessageEventVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedEventVersion, event.Version)
	}
	if event.OccurredAt.IsZero() {
		return fmt.Errorf("%w: occurredAt is required", ErrInvalidMessageEvent)
	}
	payload := event.Payload
	if payload.MessageID <= 0 || payload.SessionID <= 0 || payload.SenderID <= 0 || payload.CreatedTime.IsZero() {
		return fmt.Errorf("%w: message identity is missing", ErrInvalidMessageEvent)
	}
	if payload.SessionType != 0 && payload.SessionType != 1 {
		return fmt.Errorf("%w: sessionType is invalid", ErrInvalidMessageEvent)
	}
	if payload.SessionType == 0 && (payload.ReceiverID <= 0 || payload.ReceiverID == payload.SenderID) {
		return fmt.Errorf("%w: receiverId is invalid", ErrInvalidMessageEvent)
	}
	// Preserve existing internal message types while matching SQL's signed
	// TINYINT and TEXT bounds. Unsupported client types are checked at ingress.
	if payload.MessageType < 0 || payload.MessageType > 127 {
		return fmt.Errorf("%w: messageType exceeds storage bounds", ErrInvalidMessageEvent)
	}
	if strings.TrimSpace(payload.Content) == "" || len(payload.Content) > 65535 {
		return fmt.Errorf("%w: content is invalid", ErrInvalidMessageEvent)
	}
	if payload.ClientMessageID != "" && len(payload.ClientMessageID) > 64 {
		return fmt.Errorf("%w: clientMessageId is invalid", ErrInvalidMessageEvent)
	}
	for key := range payload.Extensions {
		if logsafe.IsSensitiveKey(key) {
			return fmt.Errorf("%w: sensitive extension key", ErrInvalidMessageEvent)
		}
	}
	return nil
}

func (event MessageEvent) KafkaKey() string {
	return strconv.FormatInt(event.Payload.SessionID, 10)
}

func EncodeMessage(event MessageEvent) ([]byte, error) {
	if err := event.Validate(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("encode RelayIM message event: %w", err)
	}
	return payload, nil
}

func DecodeMessage(payload []byte) (MessageEvent, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var event MessageEvent
	if err := decoder.Decode(&event); err != nil {
		return MessageEvent{}, fmt.Errorf("decode RelayIM message event: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return MessageEvent{}, fmt.Errorf("decode RelayIM message event: trailing JSON value")
	}
	if err := event.Validate(); err != nil {
		return MessageEvent{}, err
	}
	return event, nil
}
