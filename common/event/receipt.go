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
	DeliveryAckEventType = "relayim.message.delivery_ack"
	ReadAckEventType     = "relayim.message.read_ack"
	ReceiptEventVersion  = 1
)

var ErrInvalidReceiptEvent = errors.New("invalid RelayIM receipt event")

type DeliveryAckPayload struct {
	MessageID      int64     `json:"messageId"`
	SessionID      int64     `json:"sessionId"`
	ReceiverUserID int64     `json:"receiverUserId"`
	AcknowledgedAt time.Time `json:"acknowledgedAt"`
}

type ReadAckPayload struct {
	MessageID      int64     `json:"messageId"`
	SessionID      int64     `json:"sessionId"`
	ReaderUserID   int64     `json:"readerUserId"`
	AcknowledgedAt time.Time `json:"acknowledgedAt"`
}

type DeliveryAckEvent Envelope[DeliveryAckPayload]
type ReadAckEvent Envelope[ReadAckPayload]

func NewDeliveryAck(eventID string, occurredAt time.Time, payload DeliveryAckPayload) DeliveryAckEvent {
	return DeliveryAckEvent{EventID: eventID, EventType: DeliveryAckEventType, Version: ReceiptEventVersion, OccurredAt: occurredAt.UTC(), Payload: payload}
}

func NewReadAck(eventID string, occurredAt time.Time, payload ReadAckPayload) ReadAckEvent {
	return ReadAckEvent{EventID: eventID, EventType: ReadAckEventType, Version: ReceiptEventVersion, OccurredAt: occurredAt.UTC(), Payload: payload}
}

func (event DeliveryAckEvent) KafkaKey() string {
	return strconv.FormatInt(event.Payload.SessionID, 10)
}
func (event ReadAckEvent) KafkaKey() string { return strconv.FormatInt(event.Payload.SessionID, 10) }

func (event DeliveryAckEvent) Validate() error {
	if err := validateReceiptEnvelope(event.EventID, event.EventType, DeliveryAckEventType, event.Version, event.OccurredAt); err != nil {
		return err
	}
	payload := event.Payload
	if payload.MessageID <= 0 || payload.SessionID <= 0 || payload.ReceiverUserID <= 0 || payload.AcknowledgedAt.IsZero() {
		return fmt.Errorf("%w: delivery ACK identity is missing", ErrInvalidReceiptEvent)
	}
	return nil
}

func (event ReadAckEvent) Validate() error {
	if err := validateReceiptEnvelope(event.EventID, event.EventType, ReadAckEventType, event.Version, event.OccurredAt); err != nil {
		return err
	}
	payload := event.Payload
	if payload.MessageID <= 0 || payload.SessionID <= 0 || payload.ReaderUserID <= 0 || payload.AcknowledgedAt.IsZero() {
		return fmt.Errorf("%w: read ACK identity is missing", ErrInvalidReceiptEvent)
	}
	return nil
}

func validateReceiptEnvelope(eventID, actualType, expectedType string, version int, occurredAt time.Time) error {
	if strings.TrimSpace(eventID) == "" || actualType != expectedType || occurredAt.IsZero() {
		return fmt.Errorf("%w: event identity is missing", ErrInvalidReceiptEvent)
	}
	if version != ReceiptEventVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedEventVersion, version)
	}
	return nil
}

func EncodeDeliveryAck(event DeliveryAckEvent) ([]byte, error) {
	if err := event.Validate(); err != nil {
		return nil, err
	}
	return encodeReceipt(event)
}

func EncodeReadAck(event ReadAckEvent) ([]byte, error) {
	if err := event.Validate(); err != nil {
		return nil, err
	}
	return encodeReceipt(event)
}

func encodeReceipt(value any) ([]byte, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode RelayIM receipt event: %w", err)
	}
	return payload, nil
}

func DecodeDeliveryAck(payload []byte) (DeliveryAckEvent, error) {
	var value DeliveryAckEvent
	if err := decodeStrict(payload, &value); err != nil {
		return DeliveryAckEvent{}, fmt.Errorf("decode RelayIM delivery ACK event: %w", err)
	}
	if err := value.Validate(); err != nil {
		return DeliveryAckEvent{}, err
	}
	return value, nil
}

func DecodeReadAck(payload []byte) (ReadAckEvent, error) {
	var value ReadAckEvent
	if err := decodeStrict(payload, &value); err != nil {
		return ReadAckEvent{}, fmt.Errorf("decode RelayIM read ACK event: %w", err)
	}
	if err := value.Validate(); err != nil {
		return ReadAckEvent{}, err
	}
	return value, nil
}

func DecodeEventType(payload []byte) (string, error) {
	var header struct {
		EventType string `json:"eventType"`
	}
	if err := json.Unmarshal(payload, &header); err != nil || strings.TrimSpace(header.EventType) == "" {
		return "", errors.New("RelayIM event type is missing")
	}
	return header.EventType, nil
}

func decodeStrict(payload []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON value")
	}
	return nil
}

type DeliveryAckNotification struct {
	Type        string    `json:"type"`
	MessageID   int64     `json:"messageId"`
	SessionID   int64     `json:"sessionId"`
	DeliveredAt time.Time `json:"deliveredAt"`
}

type ReadAckNotification struct {
	Type               string     `json:"type"`
	SessionID          int64      `json:"sessionId"`
	MessageID          int64      `json:"messageId"`
	ReaderUserID       int64      `json:"readerUserId"`
	ReadAt             time.Time  `json:"readAt"`
	MessageCreatedTime *time.Time `json:"messageCreatedTime,omitempty"`
}

type AckResultNotification struct {
	Type      string `json:"type"`
	Success   bool   `json:"success"`
	Code      string `json:"code,omitempty"`
	SessionID int64  `json:"sessionId"`
	MessageID int64  `json:"messageId"`
}

func EncodeDeliveryAckNotification(messageID, sessionID int64, deliveredAt time.Time) ([]byte, error) {
	if messageID <= 0 || sessionID <= 0 || deliveredAt.IsZero() {
		return nil, errors.New("invalid delivery ACK notification")
	}
	return json.Marshal(DeliveryAckNotification{Type: "delivery_ack", MessageID: messageID, SessionID: sessionID, DeliveredAt: deliveredAt.UTC()})
}

func EncodeReadAckNotification(sessionID, messageID, readerUserID int64, readAt time.Time, position ...time.Time) ([]byte, error) {
	if sessionID <= 0 || messageID <= 0 || readerUserID <= 0 || readAt.IsZero() {
		return nil, errors.New("invalid read ACK notification")
	}
	value := ReadAckNotification{Type: "read_ack", SessionID: sessionID, MessageID: messageID, ReaderUserID: readerUserID, ReadAt: readAt.UTC()}
	if len(position) > 0 {
		if position[0].IsZero() {
			return nil, errors.New("invalid read ACK position")
		}
		created := MessageTime(position[0])
		value.MessageCreatedTime = &created
	}
	return json.Marshal(value)
}

func EncodeAckResultNotification(ackType string, success bool, code string, sessionID, messageID int64) ([]byte, error) {
	if (ackType != "deliver_ack" && ackType != "read_ack") || sessionID <= 0 || messageID <= 0 || (success && code != "") || (!success && strings.TrimSpace(code) == "") {
		return nil, errors.New("invalid ACK result notification")
	}
	return json.Marshal(AckResultNotification{Type: ackType + "_result", Success: success, Code: code, SessionID: sessionID, MessageID: messageID})
}

func ValidateRealtimeDelivery(payload []byte, messageID int64) error {
	if canonical, err := DecodeMessage(payload); err == nil {
		if canonical.Payload.MessageID != messageID {
			return errors.New("canonical delivery messageId mismatch")
		}
		return nil
	}
	var header struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(payload, &header); err != nil {
		return errors.New("invalid Realtime delivery payload")
	}
	switch header.Type {
	case "notification_new":
		var value NotificationReminder
		if err := decodeStrict(payload, &value); err != nil || value.NotificationID <= 0 || value.NotificationID != messageID {
			return errors.New("invalid notification reminder")
		}
	case "delivery_ack":
		var value DeliveryAckNotification
		if err := decodeStrict(payload, &value); err != nil || value.MessageID != messageID || value.SessionID <= 0 || value.DeliveredAt.IsZero() {
			return errors.New("invalid delivery ACK notification")
		}
	case "read_ack":
		var value ReadAckNotification
		if err := decodeStrict(payload, &value); err != nil || value.MessageID != messageID || value.SessionID <= 0 || value.ReaderUserID <= 0 || value.ReadAt.IsZero() {
			return errors.New("invalid read ACK notification")
		}
	case "deliver_ack_result", "read_ack_result":
		var value AckResultNotification
		if err := decodeStrict(payload, &value); err != nil || value.MessageID != messageID || value.SessionID <= 0 || (value.Success && value.Code != "") || (!value.Success && strings.TrimSpace(value.Code) == "") {
			return errors.New("invalid ACK result notification")
		}
	default:
		return errors.New("unsupported Realtime delivery payload")
	}
	return nil
}
