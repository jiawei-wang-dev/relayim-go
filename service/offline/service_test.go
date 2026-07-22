package offline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type fakeRepository struct {
	ack           int64
	messages      []generated.Message
	notifications []generated.SystemNotification
	memberErr     error
	advances      []int64
	beforeCalls   int
	beforeID      int64
}

func (f *fakeRepository) Membership(context.Context, int64, int64) (int64, error) {
	return f.ack, f.memberErr
}
func (f *fakeRepository) MessagesAfter(_ context.Context, _ int64, after int64, limit int) ([]generated.Message, error) {
	var rows []generated.Message
	for _, row := range f.messages {
		if row.MessageId > after {
			rows = append(rows, row)
		}
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}
func (f *fakeRepository) MessagesBefore(_ context.Context, _ int64, _ time.Time, beforeID int64, _ int) ([]generated.Message, error) {
	f.beforeCalls++
	f.beforeID = beforeID
	return append([]generated.Message(nil), f.messages...), nil
}
func (f *fakeRepository) MessageExists(_ context.Context, _ int64, id int64) (bool, error) {
	for _, row := range f.messages {
		if row.MessageId == id {
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeRepository) AdvanceACK(_ context.Context, _ int64, _ int64, id int64) (int64, error) {
	if id < f.ack {
		return f.ack, nil
	}
	ok, _ := f.MessageExists(context.Background(), 0, id)
	if !ok {
		return f.ack, ErrACKBeyondKnownMessage
	}
	if id > f.ack {
		f.ack = id
		f.advances = append(f.advances, id)
	}
	return f.ack, nil
}
func (f *fakeRepository) Summaries(context.Context, int64, int) ([]Summary, error) {
	return []Summary{{SessionID: 9, Unread: 2}}, nil
}
func (f *fakeRepository) InsertNotification(_ context.Context, p event.NotificationPayload) (bool, error) {
	f.notifications = append(f.notifications, generated.SystemNotification{Id: p.NotificationID, MessageId: p.MessageID, ReceiverId: p.ReceiverID})
	return true, nil
}
func (f *fakeRepository) UnreadNotifications(context.Context, int64, int, int) ([]generated.SystemNotification, error) {
	return f.notifications, nil
}
func (f *fakeRepository) UnreadNotificationCount(context.Context, int64) (int64, error) {
	return int64(len(f.notifications)), nil
}
func (f *fakeRepository) MarkNotification(context.Context, int64, []int64) (int64, error) {
	return 1, nil
}
func (f *fakeRepository) MarkAllNotifications(context.Context, int64) (int64, error) {
	return int64(len(f.notifications)), nil
}

type fakeCache struct {
	rows    []generated.Message
	err     error
	removed int64
}

func (f *fakeCache) Put(_ context.Context, row generated.Message) error {
	f.rows = append(f.rows, row)
	return f.err
}
func (f *fakeCache) Before(context.Context, int64, time.Time, int64, int) ([]generated.Message, error) {
	return append([]generated.Message(nil), f.rows...), f.err
}
func (f *fakeCache) RemoveThrough(_ context.Context, _ int64, id int64) error {
	f.removed = id
	return f.err
}

func TestPullDoesNotAdvanceAndResponseLossCanRetry(t *testing.T) {
	now := time.Now()
	repository := &fakeRepository{messages: []generated.Message{{MessageId: 11, SessionId: 9, CreatedTime: now}, {MessageId: 12, SessionId: 9, CreatedTime: now}}}
	service, _ := NewService(repository, &fakeCache{})
	first, ack, err := service.Pull(context.Background(), 3, 9, 100)
	if err != nil || ack != 0 || len(first) != 2 {
		t.Fatalf("first pull: rows=%d ack=%d err=%v", len(first), ack, err)
	}
	second, _, _ := service.Pull(context.Background(), 3, 9, 100)
	if len(second) != 2 || repository.ack != 0 {
		t.Fatalf("pull advanced ACK or lost response: rows=%d ack=%d", len(second), repository.ack)
	}
}
func TestACKIsMonotonicAndRejectsUnknownBoundary(t *testing.T) {
	repository := &fakeRepository{messages: []generated.Message{{MessageId: 11}, {MessageId: 12}}}
	cache := &fakeCache{}
	service, _ := NewService(repository, cache)
	if got, err := service.ACK(context.Background(), 3, 9, 12); err != nil || got != 12 || cache.removed != 0 {
		t.Fatalf("ACK=%d removed=%d err=%v", got, cache.removed, err)
	}
	if got, err := service.ACK(context.Background(), 3, 9, 11); err != nil || got != 12 {
		t.Fatalf("small ACK=%d err=%v", got, err)
	}
	if _, err := service.ACK(context.Background(), 3, 9, 99); !errors.Is(err, ErrACKBeyondKnownMessage) {
		t.Fatalf("unknown ACK error=%v", err)
	}
}

func TestACKDoesNotDependOnSharedCacheAvailability(t *testing.T) {
	repository := &fakeRepository{messages: []generated.Message{{MessageId: 12}}}
	service, _ := NewService(repository, &fakeCache{err: errors.New("redis down")})
	current, err := service.ACK(context.Background(), 3, 9, 12)
	if err != nil || current != 12 || repository.ack != 12 {
		t.Fatalf("current=%d durable=%d err=%v", current, repository.ack, err)
	}
}
func TestHistoryMergesDeduplicatesAndFallsBack(t *testing.T) {
	now := time.Now().UTC()
	cold := generated.Message{MessageId: 1, SessionId: 9, CreatedTime: now.Add(-8 * 24 * time.Hour)}
	dupe := generated.Message{MessageId: 2, SessionId: 9, CreatedTime: now.Add(-time.Hour)}
	hot := generated.Message{MessageId: 3, SessionId: 9, CreatedTime: now.Add(-time.Minute)}
	repository := &fakeRepository{messages: []generated.Message{cold, dupe}}
	cache := &fakeCache{rows: []generated.Message{hot, dupe}}
	service, _ := NewService(repository, cache)
	rows, err := service.History(context.Background(), 3, 9, now.Add(time.Hour), 99, 10)
	if err != nil || len(rows) != 3 || rows[0].MessageId != 3 || rows[2].MessageId != 1 {
		t.Fatalf("merged history=%v err=%v", ids(rows), err)
	}
	cache.err = errors.New("redis down")
	rows, err = service.History(context.Background(), 3, 9, now.Add(time.Hour), 99, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("fallback rows=%d err=%v", len(rows), err)
	}
}
func TestHistoryRejectsNonMember(t *testing.T) {
	repository := &fakeRepository{memberErr: ErrForbidden}
	service, _ := NewService(repository, &fakeCache{})
	if _, err := service.History(context.Background(), 7, 9, time.Now(), 99, 10); !errors.Is(err, ErrForbidden) {
		t.Fatalf("error=%v", err)
	}
}

func TestHistoryHotPageAvoidsColdQuery(t *testing.T) {
	now := time.Now().UTC()
	repository := &fakeRepository{}
	cache := &fakeCache{rows: []generated.Message{{MessageId: 2, CreatedTime: now}, {MessageId: 1, CreatedTime: now}}}
	service, _ := NewService(repository, cache)
	rows, err := service.History(context.Background(), 3, 9, now.Add(time.Second), 99, 2)
	if err != nil || len(rows) != 2 || repository.beforeCalls != 0 {
		t.Fatalf("rows=%d cold_queries=%d err=%v", len(rows), repository.beforeCalls, err)
	}
}
func ids(rows []generated.Message) []int64 {
	result := make([]int64, len(rows))
	for i, row := range rows {
		result[i] = row.MessageId
	}
	return result
}
