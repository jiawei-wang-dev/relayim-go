package event_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
)

func validMessage() event.MessageEvent {
	now := time.Date(2026, 7, 22, 1, 2, 3, 0, time.UTC)
	return event.NewMessage("event-1", "trace-1", "request-1", now, event.MessagePayload{MessageID: 10, ClientMessageID: "client-1", SessionID: 20, SessionType: 0, SenderID: 30, ReceiverID: 31, MessageType: 1, Content: "hello", CreatedTime: now})
}

func TestMessageSchemaRoundTripIsNotDoubleEncoded(t *testing.T) {
	payload, err := event.EncodeMessage(validMessage())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(payload, []byte(`"payload":{"messageId"`)) || bytes.Contains(payload, []byte(`"payload":"{`)) {
		t.Fatalf("payload was not encoded as one typed object: %s", payload)
	}
	decoded, err := event.DecodeMessage(payload)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Payload.MessageID != 10 || decoded.KafkaKey() != "20" {
		t.Fatalf("unexpected round trip: %#v", decoded)
	}
}

func TestMessageSchemaRejectsMissingAndUnsupportedVersion(t *testing.T) {
	message := validMessage()
	message.Payload.MessageID = 0
	if _, err := event.EncodeMessage(message); !errors.Is(err, event.ErrInvalidMessageEvent) {
		t.Fatalf("missing field error: %v", err)
	}
	message = validMessage()
	message.Version = 2
	if _, err := event.EncodeMessage(message); !errors.Is(err, event.ErrUnsupportedEventVersion) {
		t.Fatalf("version error: %v", err)
	}
}

func TestMessageSchemaRejectsSensitiveExtensionsAndUnknownFields(t *testing.T) {
	message := validMessage()
	message.Payload.Extensions = map[string]string{"accessToken": "must-not-enter-event"}
	if _, err := event.EncodeMessage(message); !errors.Is(err, event.ErrInvalidMessageEvent) {
		t.Fatalf("sensitive extension error: %v", err)
	}
	payload, _ := event.EncodeMessage(validMessage())
	payload = bytes.Replace(payload, []byte(`"eventId"`), []byte(`"unknown":1,"eventId"`), 1)
	if _, err := event.DecodeMessage(payload); err == nil {
		t.Fatal("unknown field was accepted")
	}
}
