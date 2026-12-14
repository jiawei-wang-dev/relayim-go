package offline

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/messagecursor"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type fakeRepository struct {
	summaries         []Summary
	ack               int64
	messages          []generated.Message
	notifications     []generated.SystemNotification
	memberErr         error
	advances          []int64
	bodyCalls         int
	beforeID          int64
	historySession    HistorySession
	historyConfigured bool
	historySessionErr error
	receipts          map[int64]DeliveryReceipt
	receiptErr        error
	receiptCalls      int
	receiptIDs        []int64
	receiptReceiver   int64
	readPosition      ReadPosition
	hasReadPosition   bool
	readErr           error
	readCalls         int
	readUserID        int64
}

func (f *fakeRepository) Membership(context.Context, int64, int64) (OfflinePosition, error) {
	return OfflinePosition{MessageID: f.ack, Sequence: f.ack}, f.memberErr
}
func (f *fakeRepository) HistorySession(context.Context, int64, int64) (HistorySession, error) {
	if f.historySessionErr != nil {
		return HistorySession{}, f.historySessionErr
	}
	if f.memberErr != nil {
		return HistorySession{}, f.memberErr
	}
	if f.historyConfigured {
		return f.historySession, nil
	}
	return HistorySession{SessionType: 1}, nil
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
func (f *fakeRepository) HistoryIDs(_ context.Context, _ int64, before time.Time, beforeID int64, limit int) ([]int64, error) {
	f.beforeID = beforeID
	rows := append([]generated.Message(nil), f.messages...)
	sort.Slice(rows, func(i, j int) bool {
		return messagecursor.After(rows[i].CreatedTime, rows[i].MessageId, rows[j].CreatedTime, rows[j].MessageId)
	})
	var result []int64
	for _, row := range rows {
		if row.CreatedTime.Before(before) || (row.CreatedTime.Equal(before) && row.MessageId < beforeID) {
			result = append(result, row.MessageId)
			if len(result) == limit {
				break
			}
		}
	}
	return result, nil
}
func (f *fakeRepository) MessagesByID(_ context.Context, _ int64, ids []int64) ([]generated.Message, error) {
	f.bodyCalls++
	var result []generated.Message
	for _, row := range f.messages {
		for _, id := range ids {
			if id == row.MessageId {
				result = append(result, row)
				break
			}
		}
	}
	return result, nil
}
func (f *fakeRepository) DeliveryReceipts(_ context.Context, receiverUserID int64, messageIDs []int64) (map[int64]DeliveryReceipt, error) {
	f.receiptCalls++
	f.receiptReceiver = receiverUserID
	f.receiptIDs = append([]int64(nil), messageIDs...)
	if f.receiptErr != nil {
		return nil, f.receiptErr
	}
	result := make(map[int64]DeliveryReceipt, len(f.receipts))
	for id, receipt := range f.receipts {
		result[id] = receipt
	}
	return result, nil
}
func (f *fakeRepository) ReadCursor(_ context.Context, userID, _ int64) (ReadPosition, bool, error) {
	f.readCalls++
	f.readUserID = userID
	return f.readPosition, f.hasReadPosition, f.readErr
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
	if f.summaries != nil {
		return f.summaries, nil
	}
	return []Summary{{SessionID: 9, Unread: 2}}, nil
}

func (f *fakeRepository) SummaryPage(ctx context.Context, userID, after int64, limit int) ([]Summary, error) {
	rows, err := f.Summaries(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	result := make([]Summary, 0)
	for _, row := range rows {
		if row.SessionID > after {
			result = append(result, row)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].SessionID < result[j].SessionID })
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (f *fakeRepository) ReadWindowIDs(_ context.Context, sessionID, userID int64, position ReadPosition, limit int) ([]int64, error) {
	rows := append([]generated.Message(nil), f.messages...)
	sort.Slice(rows, func(i, j int) bool {
		return messagecursor.After(rows[j].CreatedTime, rows[j].MessageId, rows[i].CreatedTime, rows[i].MessageId)
	})
	ids := make([]int64, 0)
	started := false
	for _, row := range rows {
		if row.SessionId == sessionID && (position.MessageID == 0 || messagecursor.After(row.CreatedTime, row.MessageId, position.CreatedTime, position.MessageID)) {
			if row.SenderId != userID {
				started = true
			}
			if !started {
				continue
			}
			ids = append(ids, row.MessageId)
			if len(ids) == limit {
				break
			}
		}
	}
	return ids, nil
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
func (f *fakeCache) ByID(_ context.Context, _ int64, ids []int64) (map[int64]generated.Message, error) {
	result := make(map[int64]generated.Message)
	for _, id := range ids {
		for _, row := range f.rows {
			if row.MessageId == id {
				result[id] = row
			}
		}
	}
	return result, f.err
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
func TestHistoryCacheGapCannotSkipSameMillisecondMessage(t *testing.T) {
	now := time.Now().UTC()
	cold := generated.Message{MessageId: 1, SessionId: 9, CreatedTime: now.Add(-8 * 24 * time.Hour)}
	missing := generated.Message{MessageId: 2, SessionId: 9, CreatedTime: now}
	hot := generated.Message{MessageId: 3, SessionId: 9, CreatedTime: now}
	repository := &fakeRepository{messages: []generated.Message{cold, missing, hot}}
	cache := &fakeCache{rows: []generated.Message{hot, cold}}
	service, _ := NewService(repository, cache)
	rows, err := service.History(context.Background(), 3, 9, now.Add(time.Hour), 99, 2)
	if err != nil || len(rows) != 2 || rows[0].Message.MessageId != 3 || rows[1].Message.MessageId != 2 {
		t.Fatalf("merged history=%v err=%v", historyIDs(rows), err)
	}
	cache.err = errors.New("redis down")
	rows, err = service.History(context.Background(), 3, 9, now, 2, 2)
	if err != nil || len(rows) != 1 || rows[0].Message.MessageId != 1 {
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
	cache := &fakeCache{rows: []generated.Message{{MessageId: 2, CreatedTime: now}, {MessageId: 1, CreatedTime: now}}}
	repository := &fakeRepository{messages: cache.rows}
	service, _ := NewService(repository, cache)
	rows, err := service.History(context.Background(), 3, 9, now.Add(time.Second), 99, 2)
	if err != nil || len(rows) != 2 || repository.bodyCalls != 0 {
		t.Fatalf("rows=%d cold_queries=%d err=%v", len(rows), repository.bodyCalls, err)
	}
}

func TestSingleHistoryEnrichesOnlyOutboundMessagesInBatches(t *testing.T) {
	now := time.Date(2026, 8, 18, 1, 2, 3, 456000000, time.UTC)
	deliveredAt := now.Add(time.Second)
	repository := &fakeRepository{
		historyConfigured: true,
		historySession:    HistorySession{SessionType: 0, PeerUserID: 2},
		messages: []generated.Message{
			{MessageId: 100, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now},
			{MessageId: 101, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now},
			{MessageId: 102, SenderId: 2, SessionId: 9, SessionType: 0, CreatedTime: now},
			{MessageId: 103, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now.Add(time.Millisecond)},
			{MessageId: 104, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now.Add(2 * time.Millisecond)},
		},
		receipts: map[int64]DeliveryReceipt{
			100: {MessageID: 100, DeliveredAt: deliveredAt},
			103: {MessageID: 103, DeliveredAt: deliveredAt.Add(time.Second)},
		},
		readPosition:    ReadPosition{MessageID: 101, CreatedTime: now},
		hasReadPosition: true,
	}
	service, _ := NewService(repository, &fakeCache{})
	rows, err := service.History(context.Background(), 1, 9, now.Add(time.Hour), 999, 10)
	if err != nil || len(rows) != 5 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	byID := make(map[int64]HistoryMessage, len(rows))
	for _, row := range rows {
		byID[row.Message.MessageId] = row
	}
	if !boolValue(byID[100].Delivered) || !boolValue(byID[100].Read) || byID[100].DeliveredAt == nil || !byID[100].DeliveredAt.Equal(deliveredAt) {
		t.Fatalf("receipt/read state=%#v", byID[100])
	}
	if !boolValue(byID[101].Read) || !boolValue(byID[101].Delivered) || byID[101].DeliveredAt != nil {
		t.Fatalf("read-implies-delivered state=%#v", byID[101])
	}
	if byID[102].Delivered != nil || byID[102].Read != nil || byID[102].DeliveredAt != nil {
		t.Fatalf("inbound message was enriched: %#v", byID[102])
	}
	if !boolValue(byID[103].Delivered) || boolValue(byID[103].Read) || byID[103].DeliveredAt == nil {
		t.Fatalf("delivered-unread state=%#v", byID[103])
	}
	if boolValue(byID[104].Delivered) || boolValue(byID[104].Read) || byID[104].DeliveredAt != nil {
		t.Fatalf("undelivered-unread state=%#v", byID[104])
	}
	if repository.receiptCalls != 1 || repository.readCalls != 1 || repository.receiptReceiver != 2 || repository.readUserID != 2 {
		t.Fatalf("receipt_calls=%d read_calls=%d receiver=%d reader=%d", repository.receiptCalls, repository.readCalls, repository.receiptReceiver, repository.readUserID)
	}
	wantIDs := []int64{100, 101, 103, 104}
	if len(repository.receiptIDs) != len(wantIDs) {
		t.Fatalf("receipt IDs=%v", repository.receiptIDs)
	}
	gotIDs := make(map[int64]bool, len(repository.receiptIDs))
	for _, id := range repository.receiptIDs {
		gotIDs[id] = true
	}
	for _, id := range wantIDs {
		if !gotIDs[id] {
			t.Fatalf("receipt IDs=%v want=%v", repository.receiptIDs, wantIDs)
		}
	}
}

func TestSingleHistoryWithoutPeerReadCursorReturnsUnread(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	repository := &fakeRepository{historyConfigured: true, historySession: HistorySession{SessionType: 0, PeerUserID: 2}, messages: []generated.Message{{MessageId: 100, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now}}}
	service, _ := NewService(repository, &fakeCache{})
	rows, err := service.History(context.Background(), 1, 9, now.Add(time.Second), 999, 10)
	if err != nil || len(rows) != 1 || boolValue(rows[0].Read) || boolValue(rows[0].Delivered) {
		t.Fatalf("rows=%#v err=%v", rows, err)
	}
}

func TestSingleHistoryHotHitAndHotColdMergeUseMySQLAckTruth(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	hot := generated.Message{MessageId: 102, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now}
	cold := generated.Message{MessageId: 101, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now.Add(-time.Millisecond)}
	newRepository := func() *fakeRepository {
		return &fakeRepository{historyConfigured: true, historySession: HistorySession{SessionType: 0, PeerUserID: 2}, messages: []generated.Message{cold, hot}, readPosition: ReadPosition{MessageID: 102, CreatedTime: now}, hasReadPosition: true}
	}

	repository := newRepository()
	service, _ := NewService(repository, &fakeCache{rows: []generated.Message{hot}})
	rows, err := service.History(context.Background(), 1, 9, now.Add(time.Second), 999, 1)
	if err != nil || len(rows) != 1 || !boolValue(rows[0].Read) || repository.bodyCalls != 0 || repository.receiptCalls != 1 || repository.readCalls != 1 {
		t.Fatalf("hot rows=%#v cold=%d receipt=%d read=%d err=%v", rows, repository.bodyCalls, repository.receiptCalls, repository.readCalls, err)
	}

	repository = newRepository()
	service, _ = NewService(repository, &fakeCache{rows: []generated.Message{hot}})
	rows, err = service.History(context.Background(), 1, 9, now.Add(time.Second), 999, 3)
	if err != nil || len(rows) != 2 || !boolValue(rows[0].Read) || !boolValue(rows[1].Read) || repository.receiptCalls != 1 || repository.readCalls != 1 {
		t.Fatalf("merged rows=%#v receipt=%d read=%d err=%v", rows, repository.receiptCalls, repository.readCalls, err)
	}
}

func TestHistoryAckStateDatabaseErrorsAreNotDowngradedToFalse(t *testing.T) {
	now := time.Now().UTC()
	message := generated.Message{MessageId: 100, SenderId: 1, SessionId: 9, SessionType: 0, CreatedTime: now}
	receiptErr := errors.New("receipt database unavailable")
	repository := &fakeRepository{historyConfigured: true, historySession: HistorySession{SessionType: 0, PeerUserID: 2}, messages: []generated.Message{message}, receiptErr: receiptErr}
	service, _ := NewService(repository, &fakeCache{})
	if _, err := service.History(context.Background(), 1, 9, now.Add(time.Second), 999, 10); !errors.Is(err, receiptErr) || repository.readCalls != 0 {
		t.Fatalf("receipt error=%v read_calls=%d", err, repository.readCalls)
	}

	readErr := errors.New("read cursor database unavailable")
	repository = &fakeRepository{historyConfigured: true, historySession: HistorySession{SessionType: 0, PeerUserID: 2}, messages: []generated.Message{message}, readErr: readErr}
	service, _ = NewService(repository, &fakeCache{})
	if _, err := service.History(context.Background(), 1, 9, now.Add(time.Second), 999, 10); !errors.Is(err, readErr) || repository.receiptCalls != 1 {
		t.Fatalf("read error=%v receipt_calls=%d", err, repository.receiptCalls)
	}
}

func TestGroupHistoryDoesNotQueryReceiptOrReadCursor(t *testing.T) {
	now := time.Now().UTC()
	repository := &fakeRepository{historyConfigured: true, historySession: HistorySession{SessionType: 1}, messages: []generated.Message{{MessageId: 100, SenderId: 1, SessionId: 9, SessionType: 1, CreatedTime: now}}}
	service, _ := NewService(repository, &fakeCache{})
	rows, err := service.History(context.Background(), 1, 9, now.Add(time.Second), 999, 10)
	if err != nil || len(rows) != 1 || rows[0].Delivered != nil || rows[0].Read != nil || repository.receiptCalls != 0 || repository.readCalls != 0 {
		t.Fatalf("rows=%#v receipt=%d read=%d err=%v", rows, repository.receiptCalls, repository.readCalls, err)
	}
}

func boolValue(value *bool) bool { return value != nil && *value }
func historyIDs(rows []HistoryMessage) []int64 {
	result := make([]int64, len(rows))
	for i, row := range rows {
		result[i] = row.Message.MessageId
	}
	return result
}

func (*fakeRepository) Project(context.Context, int64, []generated.Message) error { return nil }
