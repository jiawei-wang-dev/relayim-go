package offline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type reminderRoute struct{ available bool }

func (r reminderRoute) Resolve(_ context.Context, id int64) (message.OnlineRoute, bool, error) {
	return message.OnlineRoute{UserID: id, NodeID: "node", ConnectionID: "connection"}, r.available, nil
}

type reminderStream struct {
	repository *fakeRepository
	sent       []message.Delivery
}

func (s *reminderStream) Add(_ context.Context, hint message.Delivery) error {
	if len(s.repository.notifications) != 1 {
		return errors.New("notification was not stored")
	}
	s.sent = append(s.sent, hint)
	return errors.New("simulated online delivery outage")
}
func TestOnlineReminderAfterSaveAndFailureDoesNotUndoNotification(t *testing.T) {
	repo := &fakeRepository{}
	stream := &reminderStream{repository: repo}
	handler, _ := NewNotificationStoreHandler(repo, &notificationDLQ{})
	now := time.Now()
	value, _ := event.EncodeNotification(event.NewNotification("e", "", now, event.NotificationPayload{NotificationID: 91, MessageID: "n", ReceiverID: 42, Type: 1, Content: `{"secret":"do not send"}`, CreatedTime: now}))
	handler.EnableOnlineReminder(reminderRoute{available: true}, stream)
	if err := handler.Handle(context.Background(), value); err != nil {
		t.Fatal(err)
	}
	if len(stream.sent) != 1 || stream.sent[0].UserID != 42 || stream.sent[0].EventJSON != `{"type":"notification_new","notificationId":91}` {
		t.Fatalf("unexpected hints: %+v", stream.sent)
	}
	if err := event.ValidateRealtimeDelivery([]byte(stream.sent[0].EventJSON), 91); err != nil {
		t.Fatal(err)
	}
	if err := event.ValidateRealtimeDelivery([]byte(stream.sent[0].EventJSON), 92); err == nil {
		t.Fatal("accepted mismatched hint")
	}
}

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
