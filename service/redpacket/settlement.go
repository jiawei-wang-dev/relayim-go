package redpacket

import (
	"context"
	"errors"
	"fmt"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type SettlementHandler struct {
	store   *Store
	state   *RedisState
	dlq     message.DeadLetterRecorder
	metrics *relaymetrics.Metrics
}

func NewSettlementHandler(store *Store, state *RedisState, dlq message.DeadLetterRecorder, metric ...*relaymetrics.Metrics) (*SettlementHandler, error) {
	if store == nil || state == nil || dlq == nil {
		return nil, errors.New("red packet settlement dependencies are required")
	}
	h := &SettlementHandler{store: store, state: state, dlq: dlq}
	if len(metric) > 0 {
		h.metrics = metric[0]
	}
	return h, nil
}
func (h *SettlementHandler) Handle(ctx context.Context, value []byte) error {
	claimed, err := event.DecodeRedPacketClaimed(value)
	if err != nil {
		err = h.dlq.Record(ctx, message.DeadLetter{Source: "redpacket-settlement", Topic: event.RedPacketClaimedTopic, Group: event.RedPacketSettlementGroup, EventType: event.RedPacketClaimedType, EventVersion: event.RedPacketEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical red packet claim rejected", Payload: value})
		if h.metrics != nil {
			h.metrics.RedPacketSettlement(map[bool]string{true: "failed", false: "failed"}[err == nil])
		}
		return err
	}
	err = h.store.SettleClaim(ctx, claimed.Payload)
	if errors.Is(err, ErrRedPacketClosed) || errors.Is(err, ErrSettlementConflict) || errors.Is(err, ErrRedPacketNotFound) {
		return h.dlq.Record(ctx, message.DeadLetter{Source: "redpacket-settlement", Topic: event.RedPacketClaimedTopic, Group: event.RedPacketSettlementGroup, EventID: claimed.EventID, EventType: claimed.EventType, EventVersion: claimed.Version, ErrorCode: "SETTLEMENT_REJECTED", ErrorMessage: "red packet claim settlement rejected", Payload: value})
	}
	if err != nil {
		if h.metrics != nil {
			h.metrics.RedPacketSettlement("failed")
		}
		return fmt.Errorf("settle red packet claim: %w", err)
	}
	if h.metrics != nil {
		h.metrics.RedPacketSettlement("success")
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
