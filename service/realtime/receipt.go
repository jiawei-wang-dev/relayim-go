package realtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
)

type ReceiptPublisher interface {
	PublishDelivery(context.Context, event.DeliveryAckPayload) error
	PublishRead(context.Context, event.ReadAckPayload) error
}

type KafkaReceiptPublisher struct {
	pusher  CanonicalPusher
	ids     MessageIDGenerator
	timeout time.Duration
}

func NewKafkaReceiptPublisher(pusher CanonicalPusher, ids MessageIDGenerator, timeout time.Duration) (*KafkaReceiptPublisher, error) {
	if pusher == nil || ids == nil || timeout <= 0 {
		return nil, errors.New("invalid receipt publisher dependencies")
	}
	return &KafkaReceiptPublisher{pusher: pusher, ids: ids, timeout: timeout}, nil
}

func (p *KafkaReceiptPublisher) PublishDelivery(ctx context.Context, payload event.DeliveryAckPayload) error {
	receipt := event.NewDeliveryAck("delivery-ack-"+strconv.FormatInt(p.ids.NextID(), 10), payload.AcknowledgedAt, payload)
	encoded, err := event.EncodeDeliveryAck(receipt)
	if err != nil {
		return err
	}
	return p.publish(ctx, receipt.KafkaKey(), encoded)
}

func (p *KafkaReceiptPublisher) PublishRead(ctx context.Context, payload event.ReadAckPayload) error {
	receipt := event.NewReadAck("read-ack-"+strconv.FormatInt(p.ids.NextID(), 10), payload.AcknowledgedAt, payload)
	encoded, err := event.EncodeReadAck(receipt)
	if err != nil {
		return err
	}
	return p.publish(ctx, receipt.KafkaKey(), encoded)
}

func (p *KafkaReceiptPublisher) publish(ctx context.Context, key string, payload []byte) error {
	publishCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	if err := p.pusher.KPushBytes(publishCtx, event.MessageTopic, key, payload); err != nil {
		return errors.New("publish message receipt event failed")
	}
	return nil
}

type ReceiptHandler struct {
	publisher ReceiptPublisher
	now       func() time.Time
}

func NewReceiptHandler(publisher ReceiptPublisher) (*ReceiptHandler, error) {
	if publisher == nil {
		return nil, errors.New("receipt handler publisher is required")
	}
	return &ReceiptHandler{publisher: publisher, now: time.Now}, nil
}

type inboundReceipt struct {
	Type      string    `json:"type"`
	MessageID wireid.ID `json:"messageId"`
	SessionID wireid.ID `json:"sessionId"`
}

func (h *ReceiptHandler) Handle(ctx context.Context, connection *Connection, payload []byte) []byte {
	var inbound inboundReceipt
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&inbound); err != nil {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_ACK"})
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_ACK"})
	}
	if inbound.MessageID <= 0 || inbound.SessionID <= 0 {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_ACK"})
	}
	now := h.now().UTC()
	var err error
	responseType := inbound.Type + "_ack"
	messageID, sessionID := int64(inbound.MessageID), int64(inbound.SessionID)
	switch inbound.Type {
	case "deliver_ack":
		err = h.publisher.PublishDelivery(ctx, event.DeliveryAckPayload{MessageID: messageID, SessionID: sessionID, ReceiverUserID: connection.userID, AcknowledgedAt: now})
	case "read_ack":
		err = h.publisher.PublishRead(ctx, event.ReadAckPayload{MessageID: messageID, SessionID: sessionID, ReaderUserID: connection.userID, AcknowledgedAt: now})
	default:
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "UNSUPPORTED_FRAME"})
	}
	if err != nil {
		return marshalOutbound(Outbound{Type: responseType, Success: false, Code: "PUBLISH_FAILED", MessageID: messageID, SessionID: sessionID})
	}
	return marshalOutbound(Outbound{Type: responseType, Success: true, MessageID: messageID, SessionID: sessionID})
}

type FrameDispatcher struct {
	messages FrameHandler
	receipts FrameHandler
}

func NewFrameDispatcher(messages, receipts FrameHandler) (*FrameDispatcher, error) {
	if messages == nil || receipts == nil {
		return nil, errors.New("frame dispatcher handlers are required")
	}
	return &FrameDispatcher{messages: messages, receipts: receipts}, nil
}

func (d *FrameDispatcher) Handle(ctx context.Context, connection *Connection, payload []byte) []byte {
	var header struct {
		Type json.RawMessage `json:"type"`
	}
	if err := json.Unmarshal(payload, &header); err == nil && len(header.Type) > 0 {
		var frameType string
		if json.Unmarshal(header.Type, &frameType) == nil && (frameType == "deliver_ack" || frameType == "read_ack") {
			return d.receipts.Handle(ctx, connection, payload)
		}
	}
	// Legacy/current chat frames carry a numeric `type`; preserve that protocol.
	return d.messages.Handle(ctx, connection, payload)
}
