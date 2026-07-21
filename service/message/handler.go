package message

import (
	"context"
	"errors"
	"fmt"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
)

type StoreHandler struct {
	store MessageStore
	dlq   DeadLetterRecorder
}

func NewStoreHandler(store MessageStore, dlq DeadLetterRecorder) (*StoreHandler, error) {
	if store == nil || dlq == nil {
		return nil, errors.New("message store handler dependencies are required")
	}
	return &StoreHandler{store: store, dlq: dlq}, nil
}

func (h *StoreHandler) Handle(ctx context.Context, payload []byte) error {
	messageEvent, err := event.DecodeMessage(payload)
	if err != nil {
		return h.dlq.Record(ctx, DeadLetter{Source: "message-store", Topic: event.MessageTopic, Group: event.StoreConsumerGroup, EventType: event.MessageEventType, EventVersion: event.MessageEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical message event rejected", Payload: payload})
	}
	_, err = h.store.InsertIdempotent(ctx, messageEvent.Payload)
	if errors.Is(err, ErrMessageIdentityConflict) {
		return h.dlq.Record(ctx, DeadLetter{Source: "message-store", Topic: event.MessageTopic, Group: event.StoreConsumerGroup, EventID: messageEvent.EventID, EventType: messageEvent.EventType, EventVersion: messageEvent.Version, ErrorCode: "IDENTITY_CONFLICT", ErrorMessage: "canonical message identity conflict", Payload: payload})
	}
	if err != nil {
		return fmt.Errorf("store canonical message: %w", err)
	}
	return nil
}
