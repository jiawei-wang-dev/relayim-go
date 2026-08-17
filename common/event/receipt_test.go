package event_test

import (
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
)

func TestReceiptEventsRoundTripAndRejectClientIdentityOmission(t *testing.T) {
	now := time.Now().UTC()
	delivery := event.NewDeliveryAck("delivery-1", now, event.DeliveryAckPayload{MessageID: 1, SessionID: 2, ReceiverUserID: 3, AcknowledgedAt: now})
	encoded, err := event.EncodeDeliveryAck(delivery)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := event.DecodeDeliveryAck(encoded)
	if err != nil || decoded.Payload.ReceiverUserID != 3 || decoded.KafkaKey() != "2" {
		t.Fatalf("decoded=%#v err=%v", decoded, err)
	}
	read := event.NewReadAck("read-1", now, event.ReadAckPayload{MessageID: 1, SessionID: 2, ReaderUserID: 3, AcknowledgedAt: now})
	encoded, err = event.EncodeReadAck(read)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = event.DecodeReadAck(encoded); err != nil {
		t.Fatal(err)
	}
	delivery.Payload.ReceiverUserID = 0
	if _, err = event.EncodeDeliveryAck(delivery); err == nil {
		t.Fatal("missing authenticated receiver was accepted")
	}
}
