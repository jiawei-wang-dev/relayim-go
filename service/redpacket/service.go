package redpacket

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type Profile struct {
	UserID           int64
	Nickname, Avatar string
}
type ProfileSource interface {
	Batch(context.Context, []int64) (map[int64]Profile, error)
}
type Service struct {
	store    *Store
	state    *RedisState
	profiles ProfileSource
	ids      IDGenerator
	validFor time.Duration
	now      func() time.Time
	random   Int63nSource
	randomMu sync.Mutex
}

func NewService(store *Store, state *RedisState, profiles ProfileSource, ids IDGenerator, validFor time.Duration, random Int63nSource) (*Service, error) {
	if store == nil || state == nil || profiles == nil || ids == nil || validFor <= 0 || random == nil {
		return nil, errors.New("red packet service dependencies are required")
	}
	return &Service{store: store, state: state, profiles: profiles, ids: ids, validFor: validFor, now: time.Now, random: random}, nil
}
func (s *Service) Send(ctx context.Context, request SendRequest) (SendResult, error) {
	if (request.Kind != TypeNormal && request.Kind != TypeLucky) || request.TotalCount < 1 || request.TotalCount > 100 || request.TotalAmount > 2000000 || request.TotalAmount < int64(request.TotalCount) {
		return SendResult{}, ErrInvalidRequest
	}
	if request.Wrapper == "" {
		request.Wrapper = "恭喜发财，大吉大利"
	}
	if len([]rune(request.Wrapper)) > 50 {
		return SendResult{}, ErrInvalidRequest
	}
	if request.ExpiresTime.IsZero() {
		request.ExpiresTime = s.now().UTC().Add(s.validFor)
	}
	var amounts []int64
	var err error
	if request.Kind == TypeNormal {
		amounts, err = AllocateNormal(request.TotalAmount, request.TotalCount)
	} else {
		s.randomMu.Lock()
		amounts, err = AllocateLucky(request.TotalAmount, request.TotalCount, s.random)
		s.randomMu.Unlock()
	}
	if err != nil {
		return SendResult{}, err
	}
	return s.store.Send(ctx, request, amounts)
}
func (s *Service) Receive(ctx context.Context, userID, packetID int64) (ClaimResult, error) {
	packet, err := s.store.FindPacket(ctx, packetID)
	if err != nil {
		return ClaimResult{}, err
	}
	if err = s.store.Authorize(ctx, userID, packet.SessionID); err != nil {
		return ClaimResult{}, err
	}
	if existing, findErr := s.store.FindReceive(ctx, packetID, userID); findErr == nil {
		return ClaimResult{Code: ClaimDuplicate, Amount: existing.Amount}, nil
	} else if !errors.Is(findErr, sqlx.ErrNotFound) {
		return ClaimResult{}, findErr
	}
	if packet.Status == StatusCompleted {
		return ClaimResult{Code: ClaimEmpty}, nil
	}
	if packet.Status == StatusExpired {
		return ClaimResult{Code: ClaimExpired}, nil
	}
	result, err := s.state.Claim(ctx, packetID, userID, "claim-"+strconv.FormatInt(s.ids.NextID(), 10))
	if err != nil {
		return result, err
	}
	if result.Code == ClaimMissing {
		if existing, findErr := s.store.FindReceive(ctx, packetID, userID); findErr == nil {
			return ClaimResult{Code: ClaimDuplicate, Amount: existing.Amount}, nil
		}
	}
	return result, nil
}

type Detail struct {
	Packet   Packet
	Records  []ReceiveRecord
	Profiles map[int64]Profile
}

func (s *Service) Basic(ctx context.Context, userID, packetID int64) (Packet, error) {
	packet, err := s.store.FindPacket(ctx, packetID)
	if err != nil {
		return packet, err
	}
	if err = s.store.Authorize(ctx, userID, packet.SessionID); err != nil {
		return packet, err
	}
	return packet, nil
}
func (s *Service) Detail(ctx context.Context, userID, packetID int64, limit int) (Detail, error) {
	packet, err := s.Basic(ctx, userID, packetID)
	if err != nil {
		return Detail{}, err
	}
	records, err := s.store.ListReceives(ctx, packetID, limit)
	if err != nil {
		return Detail{}, err
	}
	ids := []int64{packet.SenderID}
	for _, record := range records {
		ids = append(ids, record.ReceiverID)
	}
	profiles, err := s.profiles.Batch(ctx, ids)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Packet: packet, Records: records, Profiles: profiles}, nil
}
