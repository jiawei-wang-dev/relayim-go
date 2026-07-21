package event

import (
	"errors"
	"testing"
	"time"
)

func TestNotificationEventStrictRoundTrip(t *testing.T) {
	now := time.Now().UTC()
	input := NewNotification("event-1", "trace-1", now, NotificationPayload{NotificationID: 12, MessageID: "friend.accepted.1", ReceiverID: 8, Type: 1, Content: `{"friendId":7}`, CreatedTime: now})
	encoded, err := EncodeNotification(input)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeNotification(encoded)
	if err != nil || decoded.Payload.ReceiverID != 8 {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if _, err = DecodeNotification(append(encoded, []byte(` {}`)...)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}
func TestNotificationEventRejectsInvalidContent(t *testing.T) {
	value := NewNotification("event-1", "", time.Now(), NotificationPayload{NotificationID: 1, MessageID: "m", ReceiverID: 2, Content: "not-json", CreatedTime: time.Now()})
	if !errors.Is(value.Validate(), ErrInvalidNotificationEvent) {
		t.Fatalf("error=%v", value.Validate())
	}
}
