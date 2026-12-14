package message

import (
	"context"
	"errors"
	"fmt"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
)

type StoreHandler struct {
	store    MessageStore
	receipts PayloadHandler
	dlq      DeadLetterRecorder
	metrics  *relaymetrics.Metrics
}

func NewStoreHandler(store MessageStore, dlq DeadLetterRecorder, metric ...*relaymetrics.Metrics) (*StoreHandler, error) {
	if store == nil || dlq == nil {
		return nil, errors.New("message store handler dependencies are required")
	}
	h := &StoreHandler{store: store, dlq: dlq}
	if len(metric) > 0 {
		h.metrics = metric[0]
	}
	return h, nil
}

func NewStoreHandlerWithReceipts(store MessageStore, receipts PayloadHandler, dlq DeadLetterRecorder, metric ...*relaymetrics.Metrics) (*StoreHandler, error) {
	if receipts == nil {
		return nil, errors.New("message receipt handler is required")
	}
	handler, err := NewStoreHandler(store, dlq, metric...)
	if err != nil {
		return nil, err
	}
	handler.receipts = receipts
	return handler, nil
}

func (h *StoreHandler) Handle(ctx context.Context, payload []byte) error {
	eventType, typeErr := event.DecodeEventType(payload)
	if typeErr == nil && (eventType == event.DeliveryAckEventType || eventType == event.ReadAckEventType) {
		if h.receipts == nil {
			return errors.New("message receipt handler is unavailable")
		}
		return h.receipts.Handle(ctx, payload)
	}
	messageEvent, err := event.DecodeMessage(payload)
	if err != nil {
		err = h.dlq.Record(ctx, DeadLetter{Source: "message-store", Topic: event.MessageTopic, Group: event.StoreConsumerGroup, EventType: event.MessageEventType, EventVersion: event.MessageEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical message event rejected", Payload: payload})
		if h.metrics != nil {
			result := "failed"
			if err == nil {
				result = "dlq"
				h.metrics.DeadLetter(event.MessageEventType, "invalid_payload")
			}
			h.metrics.MessageStore(result)
		}
		return err
	}
	_, err = h.store.InsertIdempotent(ctx, messageEvent.Payload)
	if errors.Is(err, ErrMessageIdentityConflict) || permanentMessageDataError(err) {
		code := "IDENTITY_CONFLICT"
		if !errors.Is(err, ErrMessageIdentityConflict) {
			code = "INVALID_MESSAGE_DATA"
		}
		err = h.dlq.Record(ctx, DeadLetter{Source: "message-store", Topic: event.MessageTopic, Group: event.StoreConsumerGroup, EventID: messageEvent.EventID, EventType: messageEvent.EventType, EventVersion: messageEvent.Version, ErrorCode: code, ErrorMessage: "canonical message rejected", Payload: payload})
		if h.metrics != nil {
			result := "failed"
			if err == nil {
				result = "dlq"
				reason := "identity_conflict"
				if code == "INVALID_MESSAGE_DATA" {
					reason = "invalid_payload"
				}
				h.metrics.DeadLetter(messageEvent.EventType, reason)
			}
			h.metrics.MessageStore(result)
		}
		return err
	}
	if err != nil {
		if h.metrics != nil {
			h.metrics.MessageStore("failed")
		}
		return fmt.Errorf("store canonical message: %w", err)
	}
	if h.metrics != nil {
		h.metrics.MessageStore("success")
	}
	return nil
}

func permanentMessageDataError(err error) bool {
	if errors.Is(err, chatmsg.ErrInvalid) {
		return true
	}
	var dbError *mysql.MySQLError
	if !errors.As(err, &dbError) {
		return false
	}
	switch dbError.Number {
	case 1264, 1292, 1366, 1406, 1452, 3819: // Range, date/value, encoding, length, foreign key, CHECK.
		return true
	default: // Deadlocks, outages and missing schema must still retry.
		return false
	}
}
