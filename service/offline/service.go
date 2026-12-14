package offline

import (
	"context"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/messagecursor"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type Service struct {
	repository Repository
	cache      HotCache
	metrics    *relaymetrics.Metrics
}

type HistoryMessage struct {
	Message     generated.Message
	Delivered   *bool
	DeliveredAt *time.Time
	Read        *bool
}

func NewService(repository Repository, cache HotCache, metric ...*relaymetrics.Metrics) (*Service, error) {
	if repository == nil || cache == nil {
		return nil, errors.New("offline service dependencies are required")
	}
	s := &Service{repository: repository, cache: cache}
	if len(metric) > 0 {
		s.metrics = metric[0]
	}
	return s, nil
}

func (s *Service) Pull(ctx context.Context, userID, sessionID int64, limit int) ([]generated.Message, int64, error) {
	started := time.Now()
	ack, err := s.repository.Membership(ctx, userID, sessionID)
	if err != nil {
		if s.metrics != nil {
			s.metrics.ObserveOfflinePull("failed", 0, time.Since(started))
		}
		return nil, 0, err
	}
	rows, err := s.repository.MessagesAfter(ctx, sessionID, ack.Sequence, limit)
	if err == nil {
		err = s.repository.Project(ctx, sessionID, rows)
	}
	if s.metrics != nil {
		result := "success"
		if err != nil {
			result = "failed"
		}
		s.metrics.ObserveOfflinePull(result, len(rows), time.Since(started))
	}
	return rows, ack.MessageID, err
}

func (s *Service) ACK(ctx context.Context, userID, sessionID, messageID int64) (int64, error) {
	value, err := s.repository.AdvanceACK(ctx, userID, sessionID, messageID)
	if s.metrics != nil {
		result := "success"
		if err != nil {
			result = "failed"
		}
		s.metrics.OfflineACK(result)
	}
	return value, err
}

func (s *Service) History(ctx context.Context, userID, sessionID int64, before time.Time, beforeID int64, limit int) ([]HistoryMessage, error) {
	session, err := s.repository.HistorySession(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 || before.IsZero() || beforeID < 1 {
		return nil, ErrInvalidCursor
	}
	rows, err := s.historyRows(ctx, sessionID, before, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return s.enrichHistory(ctx, userID, sessionID, session, rows)
}

func (s *Service) historyRows(ctx context.Context, sessionID int64, before time.Time, beforeID int64, limit int) ([]generated.Message, error) {
	ids, err := s.repository.HistoryIDs(ctx, sessionID, before, beforeID, limit)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.rowsByIDs(ctx, sessionID, ids)
}

func (s *Service) ReadWindow(ctx context.Context, userID, sessionID int64, limit int) ([]HistoryMessage, ReadPosition, error) {
	if sessionID <= 0 || limit < 1 || limit > 100 {
		return nil, ReadPosition{}, ErrInvalidCursor
	}
	session, err := s.repository.HistorySession(ctx, userID, sessionID)
	if err != nil {
		return nil, ReadPosition{}, err
	}
	position, _, err := s.repository.ReadCursor(ctx, userID, sessionID)
	if err != nil {
		return nil, ReadPosition{}, err
	}
	ids, err := s.repository.ReadWindowIDs(ctx, sessionID, userID, position, limit)
	if err != nil {
		return nil, position, err
	}
	rows, err := s.rowsByIDs(ctx, sessionID, ids)
	if err != nil {
		return nil, position, err
	}
	result, err := s.enrichHistory(ctx, userID, sessionID, session, rows)
	return result, position, err
}

func (s *Service) rowsByIDs(ctx context.Context, sessionID int64, ids []int64) ([]generated.Message, error) {
	if len(ids) == 0 {
		return []generated.Message{}, nil
	}
	byID, err := s.cache.ByID(ctx, sessionID, ids)
	if err != nil || byID == nil {
		byID = make(map[int64]generated.Message, len(ids))
	}
	var missing []int64
	for _, id := range ids {
		if _, found := byID[id]; !found {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		cold, err := s.repository.MessagesByID(ctx, sessionID, missing)
		if err != nil {
			return nil, err
		}
		for _, row := range cold {
			byID[row.MessageId] = row
		}
	}
	rows := make([]generated.Message, 0, len(ids))
	for _, id := range ids {
		row, found := byID[id]
		if !found {
			return nil, errors.New("history page changed during retrieval")
		}
		rows = append(rows, row)
	}
	if err := s.repository.Project(ctx, sessionID, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Service) enrichHistory(ctx context.Context, userID, sessionID int64, session HistorySession, rows []generated.Message) ([]HistoryMessage, error) {
	result := make([]HistoryMessage, len(rows))
	for index, row := range rows {
		result[index].Message = row
	}
	if session.SessionType != 0 {
		return result, nil
	}
	messageIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.SenderId == userID && row.SessionType == 0 {
			messageIDs = append(messageIDs, row.MessageId)
		}
	}
	if len(messageIDs) == 0 {
		return result, nil
	}
	receipts, err := s.repository.DeliveryReceipts(ctx, session.PeerUserID, messageIDs)
	if err != nil {
		return nil, err
	}
	peerRead, hasPeerRead, err := s.repository.ReadCursor(ctx, session.PeerUserID, sessionID)
	if err != nil {
		return nil, err
	}
	for index := range result {
		row := result[index].Message
		if row.SenderId != userID || row.SessionType != 0 {
			continue
		}
		read := hasPeerRead && messagecursor.AtOrBefore(row.CreatedTime, row.MessageId, peerRead.CreatedTime, peerRead.MessageID)
		receipt, receiptDelivered := receipts[row.MessageId]
		delivered := receiptDelivered || read
		result[index].Read = boolPointer(read)
		result[index].Delivered = boolPointer(delivered)
		if receiptDelivered {
			deliveredAt := receipt.DeliveredAt.UTC()
			result[index].DeliveredAt = &deliveredAt
		}
	}
	return result, nil
}

func boolPointer(value bool) *bool { return &value }
func (s *Service) Summaries(ctx context.Context, userID int64) ([]Summary, error) {
	return s.repository.Summaries(ctx, userID, 100)
}

type SummaryPage struct {
	Items         []Summary `json:"items"`
	NextSessionID int64     `json:"nextSessionId"`
	HasMore       bool      `json:"hasMore"`
}

func (s *Service) SummaryPage(ctx context.Context, userID, afterSessionID int64, limit int) (SummaryPage, error) {
	if userID <= 0 || afterSessionID < 0 || limit < 1 || limit > 100 {
		return SummaryPage{}, ErrInvalidCursor
	}
	rows, err := s.repository.SummaryPage(ctx, userID, afterSessionID, limit+1)
	if err != nil {
		return SummaryPage{}, err
	}
	result := SummaryPage{Items: rows, HasMore: len(rows) > limit}
	if result.HasMore {
		result.Items = rows[:limit]
		result.NextSessionID = result.Items[len(result.Items)-1].SessionID
	}
	return result, nil
}
func (s *Service) Notifications(ctx context.Context, userID int64, page, size int) ([]generated.SystemNotification, error) {
	if page < 1 {
		return nil, ErrInvalidCursor
	}
	return s.repository.UnreadNotifications(ctx, userID, (page-1)*size, size)
}
func (s *Service) NotificationCount(ctx context.Context, userID int64) (int64, error) {
	return s.repository.UnreadNotificationCount(ctx, userID)
}
func (s *Service) MarkNotifications(ctx context.Context, userID int64, ids []int64) (int64, error) {
	return s.repository.MarkNotification(ctx, userID, ids)
}
func (s *Service) MarkAllNotifications(ctx context.Context, userID int64) (int64, error) {
	return s.repository.MarkAllNotifications(ctx, userID)
}
