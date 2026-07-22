package offline

import (
	"context"
	"errors"
	"time"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type Service struct {
	repository Repository
	cache      HotCache
	metrics    *relaymetrics.Metrics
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
	rows, err := s.repository.MessagesAfter(ctx, sessionID, ack, limit)
	if s.metrics != nil {
		result := "success"
		if err != nil {
			result = "failed"
		}
		s.metrics.ObserveOfflinePull(result, len(rows), time.Since(started))
	}
	return rows, ack, err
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

func (s *Service) History(ctx context.Context, userID, sessionID int64, before time.Time, beforeID int64, limit int) ([]generated.Message, error) {
	if _, err := s.repository.Membership(ctx, userID, sessionID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 || before.IsZero() || beforeID < 1 {
		return nil, ErrInvalidCursor
	}
	hot, cacheErr := s.cache.Before(ctx, sessionID, before, beforeID, limit)
	if cacheErr == nil && len(hot) >= limit {
		sortMessages(hot)
		return trim(hot, limit), nil
	}
	cold, err := s.repository.MessagesBefore(ctx, sessionID, before, beforeID, limit)
	if err != nil {
		return nil, err
	}
	if cacheErr != nil {
		return trim(cold, limit), nil
	}
	byID := make(map[int64]generated.Message, len(hot)+len(cold))
	for _, row := range cold {
		byID[row.MessageId] = row
	}
	for _, row := range hot {
		byID[row.MessageId] = row
	}
	rows := make([]generated.Message, 0, len(byID))
	for _, row := range byID {
		rows = append(rows, row)
	}
	sortMessages(rows)
	return trim(rows, limit), nil
}
func trim(rows []generated.Message, limit int) []generated.Message {
	if len(rows) > limit {
		return rows[:limit]
	}
	return rows
}
func (s *Service) Summaries(ctx context.Context, userID int64) ([]Summary, error) {
	return s.repository.Summaries(ctx, userID, 100)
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
