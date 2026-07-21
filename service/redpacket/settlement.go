package redpacket

import (
	"context"
	"errors"
	"fmt"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type SettlementHandler struct {
	store *Store
	state *RedisState
	dlq   message.DeadLetterRecorder
}

func NewSettlementHandler(store *Store, state *RedisState, dlq message.DeadLetterRecorder) (*SettlementHandler, error) {
	if store == nil || state == nil || dlq == nil {
		return nil, errors.New("red packet settlement dependencies are required")
	}
	return &SettlementHandler{store: store, state: state, dlq: dlq}, nil
}
func (h *SettlementHandler) Handle(ctx context.Context, value []byte) error {
	claimed, err := event.DecodeRedPacketClaimed(value)
	if err != nil {
		return h.dlq.Record(ctx, message.DeadLetter{Source: "redpacket-settlement", Topic: event.RedPacketClaimedTopic, Group: event.RedPacketSettlementGroup, EventType: event.RedPacketClaimedType, EventVersion: event.RedPacketEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical red packet claim rejected", Payload: value})
	}
	err = h.store.SettleClaim(ctx, claimed.Payload)
	if errors.Is(err, ErrRedPacketClosed) || errors.Is(err, ErrSettlementConflict) || errors.Is(err, ErrRedPacketNotFound) {
		return h.dlq.Record(ctx, message.DeadLetter{Source: "redpacket-settlement", Topic: event.RedPacketClaimedTopic, Group: event.RedPacketSettlementGroup, EventID: claimed.EventID, EventType: claimed.EventType, EventVersion: claimed.Version, ErrorCode: "SETTLEMENT_REJECTED", ErrorMessage: "red packet claim settlement rejected", Payload: value})
	}
	if err != nil {
		return fmt.Errorf("settle red packet claim: %w", err)
	}
	packet, err := h.store.FindPacket(ctx, claimed.Payload.RedPacketID)
	if err != nil {
		return err
	}
	if packet.Status == StatusCompleted {
		if err = h.state.Cleanup(ctx, packet.RedPacketID); err != nil {
			return fmt.Errorf("cleanup completed red packet: %w", err)
		}
	}
	return nil
}
