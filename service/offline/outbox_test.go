package offline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type fakeOutboxStore struct {
	rows      []generated.OutboxEvent
	published []int64
	retried   []int64
}

func (f *fakeOutboxStore) PendingNotifications(context.Context, int) ([]generated.OutboxEvent, error) {
	return f.rows, nil
}
func (f *fakeOutboxStore) MarkOutboxPublished(_ context.Context, id int64) error {
	f.published = append(f.published, id)
	return nil
}
func (f *fakeOutboxStore) MarkOutboxRetry(_ context.Context, id int64, _ time.Time, _ string) error {
	f.retried = append(f.retried, id)
	return nil
}

type fakeCanonicalPublisher struct {
	values [][]byte
	err    error
}

func (f *fakeCanonicalPublisher) KPushBytes(_ context.Context, _, _ string, value []byte) error {
	f.values = append(f.values, value)
	return f.err
}
func TestNotificationOutboxPublishesCanonicalEventThenMarks(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeOutboxStore{rows: []generated.OutboxEvent{{EventId: 7, Payload: []byte(`{"notificationId":8,"messageId":"friend-8","receiverId":9,"type":1,"content":{"friendId":3}}`), CreatedTime: now}}}
	publisher := &fakeCanonicalPublisher{}
	runner, _ := NewNotificationOutboxRunner(store, publisher, time.Millisecond)
	if err := runner.publishBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(publisher.values) != 1 || len(store.published) != 1 || len(store.retried) != 0 {
		t.Fatalf("published=%d marked=%v retried=%v", len(publisher.values), store.published, store.retried)
	}
}
func TestNotificationOutboxRetriesPublishFailureWithoutMarkingPublished(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeOutboxStore{rows: []generated.OutboxEvent{{EventId: 7, Payload: []byte(`{"notificationId":8,"messageId":"friend-8","receiverId":9,"type":1,"content":{}}`), CreatedTime: now}}}
	publisher := &fakeCanonicalPublisher{err: errors.New("kafka down")}
	runner, _ := NewNotificationOutboxRunner(store, publisher, time.Millisecond)
	if err := runner.publishBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.published) != 0 || len(store.retried) != 1 {
		t.Fatalf("published=%v retried=%v", store.published, store.retried)
	}
}
