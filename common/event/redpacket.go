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
	RedPacketCreatedType     = "relayim.redpacket.created"
	RedPacketClaimedType     = "relayim.redpacket.claimed"
	RedPacketEventVersion    = 1
	RedPacketClaimedTopic    = "redpacket-claimed-topic"
	RedPacketSettlementGroup = "relayim-redpacket-settlement-v1"
)

var ErrInvalidRedPacketEvent = errors.New("invalid RelayIM red packet event")

type RedPacketOutboxPayload struct {
	RedPacketID int64        `json:"redPacketId"`
	ExpiresTime time.Time    `json:"expiresTime"`
	Amounts     []int64      `json:"amounts"`
	Message     MessageEvent `json:"message"`
}
type RedPacketClaimedPayload struct {
	ClaimID     string    `json:"claimId"`
	RedPacketID int64     `json:"redPacketId"`
	ReceiverID  int64     `json:"receiverId"`
	Amount      int64     `json:"amount"`
	ReceivedAt  time.Time `json:"receivedAt"`
}
type RedPacketClaimedEvent Envelope[RedPacketClaimedPayload]

func NewRedPacketClaimed(eventID string, occurredAt time.Time, payload RedPacketClaimedPayload) RedPacketClaimedEvent {
	return RedPacketClaimedEvent{EventID: eventID, EventType: RedPacketClaimedType, Version: RedPacketEventVersion, OccurredAt: occurredAt.UTC(), Payload: payload}
}
func (e RedPacketClaimedEvent) Validate() error {
	if strings.TrimSpace(e.EventID) == "" || e.EventType != RedPacketClaimedType || e.Version != RedPacketEventVersion || e.OccurredAt.IsZero() || e.Payload.ClaimID == "" || e.Payload.RedPacketID <= 0 || e.Payload.ReceiverID <= 0 || e.Payload.Amount <= 0 || e.Payload.ReceivedAt.IsZero() {
		return ErrInvalidRedPacketEvent
	}
	return nil
}
func (e RedPacketClaimedEvent) KafkaKey() string { return strconv.FormatInt(e.Payload.RedPacketID, 10) }
func EncodeRedPacketClaimed(e RedPacketClaimedEvent) ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	value, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("encode RelayIM red packet event: %w", err)
	}
	return value, nil
}
func DecodeRedPacketClaimed(value []byte) (RedPacketClaimedEvent, error) {
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.DisallowUnknownFields()
	var e RedPacketClaimedEvent
	if err := decoder.Decode(&e); err != nil {
		return e, fmt.Errorf("decode RelayIM red packet event: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return e, ErrInvalidRedPacketEvent
	}
	if err := e.Validate(); err != nil {
		return e, err
	}
	return e, nil
}
