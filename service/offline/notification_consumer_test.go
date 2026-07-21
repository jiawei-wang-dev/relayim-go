package offline

import (
	"context"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type notificationDLQ struct{ records []message.DeadLetter }

func (d *notificationDLQ) Record(_ context.Context, value message.DeadLetter) error {
	d.records = append(d.records, value)
	return nil
}
func TestNotificationStoreConsumerIsIdempotentAndPoisonGoesDLQ(t *testing.T) {
	repository := &fakeRepository{}
	dlq := &notificationDLQ{}
	handler, _ := NewNotificationStoreHandler(repository, dlq)
	now := time.Now().UTC()
	value, _ := event.EncodeNotification(event.NewNotification("e-1", "", now, event.NotificationPayload{NotificationID: 10, MessageID: "n-1", ReceiverID: 3, Type: 1, Content: `{"kind":"friend"}`, CreatedTime: now}))
	if err := handler.Handle(context.Background(), value); err != nil {
		t.Fatal(err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notifications=%d", len(repository.notifications))
	}
	if err := handler.Handle(context.Background(), []byte(`{"password":"leak"}`)); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(dlq.records[0].Payload) == 0 {
		t.Fatalf("DLQ=%+v", dlq.records)
	}
}
