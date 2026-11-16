package model

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	ErrInvalidLimit        = errors.New("model query limit must be between 1 and 500")
	ErrEmptyIdentifiers    = errors.New("model query identifiers must not be empty")
	ErrTransactionRequired = errors.New("model operation requires txctx.WithTransaction")
	ErrUnsafeDeadLetter    = errors.New("dead-letter error message is not safe to persist")
)

type Contract interface {
	FindMessagesBefore(context.Context, int64, time.Time, int64, int) ([]generated.Message, error)
	FindMessagesByIDs(context.Context, []int64) ([]generated.Message, error)
	AdvanceSessionACK(context.Context, int64, int64, int64, time.Time) (bool, error)
	FindFriend(context.Context, int64, int64) (*generated.Friend, error)
	FindFriendApplication(context.Context, int64, int64) (*generated.ApplyFriend, error)
	FindMemberIDs(context.Context, int64) ([]int64, error)
	FindMembersBySessions(context.Context, []int64) ([]generated.UserSession, error)
	LockPendingOutbox(context.Context, time.Time, int) ([]generated.OutboxEvent, error)
	InsertDeadLetter(context.Context, *generated.DeadLetterEvent) error
	TransitionRedPacket(context.Context, int64, int64, int64, int64, int64, time.Time) (bool, error)
	FindRedPacketReceive(context.Context, int64, int64) (*generated.RedPacketReceive, error)
}

type Store struct {
	base *generated.Store
}

func NewStore(conn sqlx.SqlConn) (*Store, error) {
	base, err := generated.NewStore(conn)
	if err != nil {
		return nil, err
	}
	return &Store{base: base}, nil
}

func (s *Store) Conn() sqlx.SqlConn {
	if s == nil || s.base == nil {
		return nil
	}
	return s.base.Conn()
}

func (s *Store) executor(ctx context.Context) sqlx.Session {
	if session := txctx.GetSession(ctx); session != nil {
		return session
	}
	return s.Conn()
}

func (s *Store) FindMessagesBefore(ctx context.Context, sessionID int64, beforeTime time.Time, beforeMessageID int64, limit int) ([]generated.Message, error) {
	if limit < 1 || limit > 500 {
		return nil, ErrInvalidLimit
	}
	var messages []generated.Message
	err := s.executor(ctx).QueryRowsCtx(ctx, &messages, `
SELECT message_id, sender_id, session_id, client_message_id, type, content, reply_id, session_type, created_time, updated_time
FROM message
WHERE session_id = ? AND (created_time < ? OR (created_time = ? AND message_id < ?))
ORDER BY created_time DESC, message_id DESC
LIMIT ?`, sessionID, beforeTime, beforeTime, beforeMessageID, limit)
	return messages, err
}

func (s *Store) FindMessagesByIDs(ctx context.Context, messageIDs []int64) ([]generated.Message, error) {
	if len(messageIDs) == 0 {
		return nil, ErrEmptyIdentifiers
	}
	if len(messageIDs) > 500 {
		return nil, ErrInvalidLimit
	}
	query, args := inQuery(`
SELECT message_id, sender_id, session_id, client_message_id, type, content, reply_id, session_type, created_time, updated_time
FROM message WHERE message_id IN (%s)`, messageIDs)
	var messages []generated.Message
	err := s.executor(ctx).QueryRowsCtx(ctx, &messages, query, args...)
	return messages, err
}

func (s *Store) AdvanceSessionACK(ctx context.Context, userID, sessionID, messageID int64, ackTime time.Time) (bool, error) {
	if messageID < 1 {
		return false, errors.New("ACK message id must be positive")
	}
	result, err := s.executor(ctx).ExecCtx(ctx, `
UPDATE user_session AS us
JOIN message AS m ON m.session_id=us.session_id AND m.message_id=?
SET us.last_ack_message_id=m.message_id, us.last_ack_offline_sequence=m.offline_sequence,
    us.last_ack_time=?, us.updated_time=UTC_TIMESTAMP(3)
WHERE us.user_id=? AND us.session_id=? AND us.status=0 AND us.last_ack_offline_sequence<m.offline_sequence`, messageID, ackTime.UTC(), userID, sessionID)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *Store) FindFriend(ctx context.Context, userID, friendID int64) (*generated.Friend, error) {
	var friend generated.Friend
	err := s.executor(ctx).QueryRowCtx(ctx, &friend, `
SELECT id, user_id, friend_id, status, created_time, updated_time
FROM friend WHERE user_id = ? AND friend_id = ? LIMIT 1`, userID, friendID)
	return &friend, err
}

func (s *Store) FindFriendApplication(ctx context.Context, senderID, receiverID int64) (*generated.ApplyFriend, error) {
	var application generated.ApplyFriend
	err := s.executor(ctx).QueryRowCtx(ctx, &application, `
SELECT apply_friend_id, sender_id, receiver_id, message, status, created_time, updated_time
FROM apply_friend WHERE sender_id = ? AND receiver_id = ? LIMIT 1`, senderID, receiverID)
	return &application, err
}

func (s *Store) FindMemberIDs(ctx context.Context, sessionID int64) ([]int64, error) {
	var rows []struct {
		UserID int64 `db:"user_id"`
	}
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `
SELECT user_id FROM user_session WHERE session_id = ? AND status = 0 ORDER BY user_id`, sessionID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	return ids, nil
}

func (s *Store) FindMembersBySessions(ctx context.Context, sessionIDs []int64) ([]generated.UserSession, error) {
	if len(sessionIDs) == 0 {
		return nil, ErrEmptyIdentifiers
	}
	if len(sessionIDs) > 500 {
		return nil, ErrInvalidLimit
	}
	query, args := inQuery(`
SELECT user_id, session_id, role, status, last_ack_message_id, last_ack_time, created_time, updated_time
FROM user_session WHERE status = 0 AND session_id IN (%s)
ORDER BY session_id, user_id`, sessionIDs)
	var members []generated.UserSession
	err := s.executor(ctx).QueryRowsCtx(ctx, &members, query, args...)
	return members, err
}

func (s *Store) LockPendingOutbox(ctx context.Context, due time.Time, limit int) ([]generated.OutboxEvent, error) {
	if txctx.GetSession(ctx) == nil {
		return nil, ErrTransactionRequired
	}
	if limit < 1 || limit > 500 {
		return nil, ErrInvalidLimit
	}
	var events []generated.OutboxEvent
	err := s.executor(ctx).QueryRowsCtx(ctx, &events, `
SELECT event_id, aggregate_type, aggregate_id, event_type, event_version, payload, status, retry_count,
       next_retry_at, last_error, created_time, updated_time, published_time
FROM outbox_event
WHERE status = 0 AND next_retry_at <= ?
ORDER BY next_retry_at, event_id
LIMIT ? FOR UPDATE SKIP LOCKED`, due.UTC(), limit)
	return events, err
}

func (s *Store) InsertDeadLetter(ctx context.Context, event *generated.DeadLetterEvent) error {
	if event == nil {
		return errors.New("dead-letter event is nil")
	}
	if !isSHA256Hex(event.PayloadDigest) || logsafe.IsSensitiveKey(event.ErrorMessage) || strings.Contains(event.ErrorMessage, "=") {
		return ErrUnsafeDeadLetter
	}
	_, err := s.executor(ctx).ExecCtx(ctx, `
INSERT INTO dead_letter_event
    (id, source, topic, consumer_group, event_id, event_type, event_version, payload_digest,
     error_code, error_message, retry_count, created_time)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.Id, event.Source, event.Topic, event.ConsumerGroup, event.EventId, event.EventType,
		event.EventVersion, event.PayloadDigest, event.ErrorCode, event.ErrorMessage, event.RetryCount, event.CreatedTime.UTC())
	return err
}

func isSHA256Hex(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func (s *Store) TransitionRedPacket(ctx context.Context, redPacketID, expectedVersion, fromStatus, toStatus, refundedAmount int64, transitionTime time.Time) (bool, error) {
	result, err := s.executor(ctx).ExecCtx(ctx, `
UPDATE red_packet
SET status = ?, version = version + 1, refunded_amount = ?,
    completed_time = CASE WHEN ? = 1 THEN ? ELSE completed_time END,
    expired_time = CASE WHEN ? = 2 THEN ? ELSE expired_time END,
    updated_time = UTC_TIMESTAMP(3)
WHERE red_packet_id = ? AND status = ? AND version = ?`,
		toStatus, refundedAmount, toStatus, transitionTime.UTC(), toStatus, transitionTime.UTC(),
		redPacketID, fromStatus, expectedVersion)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *Store) FindRedPacketReceive(ctx context.Context, redPacketID, receiverID int64) (*generated.RedPacketReceive, error) {
	var receive generated.RedPacketReceive
	err := s.executor(ctx).QueryRowCtx(ctx, &receive, `
SELECT red_packet_receive_id, red_packet_id, receiver_id, amount, received_at, created_time, updated_time
FROM red_packet_receive WHERE red_packet_id = ? AND receiver_id = ? LIMIT 1`, redPacketID, receiverID)
	return &receive, err
}

func inQuery(template string, ids []int64) (string, []any) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for index, id := range ids {
		placeholders[index] = "?"
		args[index] = id
	}
	return fmt.Sprintf(template, strings.Join(placeholders, ",")), args
}

var _ Contract = (*Store)(nil)
