package event

import (
	"testing"
	"time"
)

func TestRedPacketClaimedStrictRoundTrip(t *testing.T) {
	now := time.Now().UTC()
	input := NewRedPacketClaimed("claim-1", now, RedPacketClaimedPayload{ClaimID: "claim-1", RedPacketID: 7, ReceiverID: 8, Amount: 9, ReceivedAt: now})
	value, err := EncodeRedPacketClaimed(input)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeRedPacketClaimed(value)
	if err != nil || decoded.Payload.Amount != 9 {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if _, err = DecodeRedPacketClaimed(append(value, []byte(` {}`)...)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}
