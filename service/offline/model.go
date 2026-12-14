package offline

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	ErrForbidden             = errors.New("offline session access forbidden")
	ErrInvalidCursor         = errors.New("offline cursor is invalid")
	ErrACKBeyondKnownMessage = errors.New("offline ACK exceeds the verified message boundary")
	ErrSingleSessionInvalid  = errors.New("single session peer membership is inconsistent")
)

type HistorySession struct {
	SessionType int32
	PeerUserID  int64
}

type DeliveryReceipt struct {
	MessageID   int64     `db:"message_id"`
	DeliveredAt time.Time `db:"delivered_at"`
}

type ReadPosition struct {
	MessageID   int64
	CreatedTime time.Time
}

type Repository interface {
	Membership(context.Context, int64, int64) (OfflinePosition, error)
	HistorySession(context.Context, int64, int64) (HistorySession, error)
	MessagesAfter(context.Context, int64, int64, int) ([]generated.Message, error)
	HistoryIDs(context.Context, int64, time.Time, int64, int) ([]int64, error)
	ReadWindowIDs(context.Context, int64, int64, ReadPosition, int) ([]int64, error)
	Project(context.Context, int64, []generated.Message) error
	MessagesByID(context.Context, int64, []int64) ([]generated.Message, error)
	DeliveryReceipts(context.Context, int64, []int64) (map[int64]DeliveryReceipt, error)
	ReadCursor(context.Context, int64, int64) (ReadPosition, bool, error)
	AdvanceACK(context.Context, int64, int64, int64) (int64, error)
	Summaries(context.Context, int64, int) ([]Summary, error)
	SummaryPage(context.Context, int64, int64, int) ([]Summary, error)
	InsertNotification(context.Context, event.NotificationPayload) (bool, error)
	UnreadNotifications(context.Context, int64, int, int) ([]generated.SystemNotification, error)
	UnreadNotificationCount(context.Context, int64) (int64, error)
	MarkNotification(context.Context, int64, []int64) (int64, error)
	MarkAllNotifications(context.Context, int64) (int64, error)
}

type OfflinePosition struct {
	MessageID int64 `db:"last_ack_message_id"`
	Sequence  int64 `db:"last_ack_offline_sequence"`
}

type SQLRepository struct{ conn sqlx.SqlConn }

func NewSQLRepository(conn sqlx.SqlConn) (*SQLRepository, error) {
	if conn == nil {
		return nil, errors.New("offline SQL connection is required")
	}
	return &SQLRepository{conn: conn}, nil
}

func (r *SQLRepository) Ping(ctx context.Context) error {
	var one int
	return r.conn.QueryRowCtx(ctx, &one, "SELECT 1")
}

func (r *SQLRepository) Membership(ctx context.Context, userID, sessionID int64) (OfflinePosition, error) {
	var ack OfflinePosition
	err := r.conn.QueryRowCtx(ctx, &ack, `SELECT last_ack_message_id,last_ack_offline_sequence FROM user_session WHERE user_id=? AND session_id=? AND status=0 LIMIT 1`, userID, sessionID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return OfflinePosition{}, ErrForbidden
	}
	return ack, err
}

func (r *SQLRepository) HistorySession(ctx context.Context, userID, sessionID int64) (HistorySession, error) {
	var rows []struct {
		SessionType int32         `db:"session_type"`
		PeerUserID  sql.NullInt64 `db:"peer_user_id"`
	}
	err := r.conn.QueryRowsCtx(ctx, &rows, `
SELECT s.type AS session_type,peer.user_id AS peer_user_id
FROM session s
JOIN user_session member ON member.session_id=s.session_id AND member.user_id=? AND member.status=0
LEFT JOIN user_session peer ON s.type=0 AND peer.session_id=s.session_id AND peer.user_id<>? AND peer.status=0
WHERE s.session_id=? AND s.status=0
ORDER BY peer.user_id
LIMIT 2`, userID, userID, sessionID)
	if err != nil {
		return HistorySession{}, err
	}
	if len(rows) == 0 {
		return HistorySession{}, ErrForbidden
	}
	result := HistorySession{SessionType: rows[0].SessionType}
	if result.SessionType != 0 {
		return result, nil
	}
	if len(rows) != 1 || !rows[0].PeerUserID.Valid || rows[0].PeerUserID.Int64 <= 0 {
		return HistorySession{}, ErrSingleSessionInvalid
	}
	result.PeerUserID = rows[0].PeerUserID.Int64
	return result, nil
}

func (r *SQLRepository) MessagesAfter(ctx context.Context, sessionID, sequence int64, limit int) ([]generated.Message, error) {
	if limit < 1 || limit > 200 {
		return nil, ErrInvalidCursor
	}
	var rows []generated.Message
	err := r.conn.QueryRowsCtx(ctx, &rows, `SELECT message_id,sender_id,session_id,client_message_id,type,content,reply_id,session_type,created_time,updated_time FROM message WHERE session_id=? AND offline_sequence>? ORDER BY offline_sequence LIMIT ?`, sessionID, sequence, limit)
	return rows, err
}

func (r *SQLRepository) HistoryIDs(ctx context.Context, sessionID int64, before time.Time, messageID int64, limit int) ([]int64, error) {
	if limit < 1 || limit > 200 || before.IsZero() || messageID < 1 {
		return nil, ErrInvalidCursor
	}
	var rows []struct {
		ID int64 `db:"message_id"`
	}
	if err := r.conn.QueryRowsCtx(ctx, &rows, `SELECT message_id FROM message WHERE session_id=? AND (created_time<? OR (created_time=? AND message_id<?)) ORDER BY created_time DESC,message_id DESC LIMIT ?`, sessionID, before.UTC(), before.UTC(), messageID, limit); err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids, nil
}

func (r *SQLRepository) MessagesByID(ctx context.Context, sessionID int64, ids []int64) ([]generated.Message, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, ErrInvalidCursor
	}
	args := []any{sessionID}
	for _, id := range ids {
		args = append(args, id)
	}
	var rows []generated.Message
	err := r.conn.QueryRowsCtx(ctx, &rows, `SELECT message_id,sender_id,session_id,client_message_id,type,content,reply_id,session_type,created_time,updated_time FROM message WHERE session_id=? AND message_id IN (`+strings.Repeat("?,", len(ids)-1)+`?)`, args...)
	return rows, err
}

func (r *SQLRepository) ReadWindowIDs(ctx context.Context, sessionID, userID int64, position ReadPosition, limit int) ([]int64, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidCursor
	}
	// Start at the first incoming unread message, not a potentially unbounded
	// prefix of the requester's own messages. Include subsequent context rows.
	query := `SELECT m.message_id FROM message m JOIN (
SELECT created_time,message_id FROM message WHERE session_id=? AND sender_id<>?`
	args := []any{sessionID, userID}
	if position.MessageID > 0 {
		query += ` AND (created_time>? OR (created_time=? AND message_id>?))`
		args = append(args, position.CreatedTime, position.CreatedTime, position.MessageID)
	}
	query += ` ORDER BY created_time,message_id LIMIT 1) first_unread
ON (m.created_time>first_unread.created_time OR (m.created_time=first_unread.created_time AND m.message_id>=first_unread.message_id))
WHERE m.session_id=? ORDER BY m.created_time,m.message_id LIMIT ?`
	args = append(args, sessionID, limit)
	var rows []struct {
		ID int64 `db:"message_id"`
	}
	if err := r.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

func (r *SQLRepository) DeliveryReceipts(ctx context.Context, receiverUserID int64, messageIDs []int64) (map[int64]DeliveryReceipt, error) {
	if receiverUserID <= 0 || len(messageIDs) > 100 {
		return nil, ErrInvalidCursor
	}
	result := make(map[int64]DeliveryReceipt, len(messageIDs))
	if len(messageIDs) == 0 {
		return result, nil
	}
	marks := make([]string, len(messageIDs))
	args := make([]any, 0, len(messageIDs)+1)
	args = append(args, receiverUserID)
	for index, messageID := range messageIDs {
		if messageID <= 0 {
			return nil, ErrInvalidCursor
		}
		marks[index] = "?"
		args = append(args, messageID)
	}
	var rows []DeliveryReceipt
	err := r.conn.QueryRowsCtx(ctx, &rows, `SELECT message_id,delivered_at FROM message_delivery_receipt WHERE receiver_user_id=? AND message_id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("query delivery receipts: %w", err)
	}
	for _, row := range rows {
		result[row.MessageID] = row
	}
	return result, nil
}

func (r *SQLRepository) ReadCursor(ctx context.Context, userID, sessionID int64) (ReadPosition, bool, error) {
	var row struct {
		MessageID   int64        `db:"last_read_message_id"`
		CreatedTime sql.NullTime `db:"last_read_message_created_time"`
	}
	err := r.conn.QueryRowCtx(ctx, &row, `SELECT last_read_message_id,last_read_message_created_time FROM user_session WHERE user_id=? AND session_id=? AND status=0 LIMIT 1`, userID, sessionID)
	if err != nil {
		if errors.Is(err, sqlx.ErrNotFound) {
			return ReadPosition{}, false, ErrForbidden
		}
		return ReadPosition{}, false, fmt.Errorf("query peer read cursor: %w", err)
	}
	if row.MessageID == 0 && !row.CreatedTime.Valid {
		return ReadPosition{}, false, nil
	}
	if row.MessageID <= 0 || !row.CreatedTime.Valid {
		return ReadPosition{}, false, errors.New("peer read cursor is inconsistent")
	}
	return ReadPosition{MessageID: row.MessageID, CreatedTime: row.CreatedTime.Time.UTC()}, true, nil
}

func (r *SQLRepository) AdvanceACK(ctx context.Context, userID, sessionID, messageID int64) (int64, error) {
	if messageID <= 0 {
		return 0, ErrInvalidCursor
	}
	current, err := r.Membership(ctx, userID, sessionID)
	if err != nil {
		return 0, err
	}
	if messageID == current.MessageID {
		return current.MessageID, nil
	}
	var sequence int64
	err = r.conn.QueryRowCtx(ctx, &sequence, `SELECT offline_sequence FROM message WHERE session_id=? AND message_id=?`, sessionID, messageID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return current.MessageID, ErrACKBeyondKnownMessage
	}
	if err != nil {
		return 0, err
	}
	if sequence <= current.Sequence {
		return current.MessageID, nil
	}
	_, err = r.conn.ExecCtx(ctx, `UPDATE user_session SET last_ack_message_id=?,last_ack_offline_sequence=?,last_ack_time=UTC_TIMESTAMP(3),updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND session_id=? AND status=0 AND last_ack_offline_sequence<?`, messageID, sequence, userID, sessionID, sequence)
	if err != nil {
		return 0, err
	}
	current, err = r.Membership(ctx, userID, sessionID)
	return current.MessageID, err
}

type Summary struct {
	SessionID     int64     `db:"session_id"`
	LastMessageID int64     `db:"last_message_id"`
	Content       string    `db:"content"`
	CreatedTime   time.Time `db:"created_time"`
	// Unread is the legacy Offline synchronization backlog, NOT unread chat.
	Unread                     int64      `db:"unread"`
	LastReadMessageID          int64      `db:"last_read_message_id" json:"lastReadMessageId"`
	LastReadMessageCreatedTime *time.Time `db:"last_read_message_created_time" json:"lastReadMessageCreatedTime,omitempty"`
	UnreadMessageCount         int64      `db:"unread_message_count" json:"unreadMessageCount"`
}

func (r *SQLRepository) Summaries(ctx context.Context, userID int64, limit int) ([]Summary, error) {
	return r.summaryRows(ctx, userID, limit, nil)
}

func (r *SQLRepository) SummaryPage(ctx context.Context, userID, afterSessionID int64, limit int) ([]Summary, error) {
	if afterSessionID < 0 {
		return nil, ErrInvalidCursor
	}
	return r.summaryRows(ctx, userID, limit, &afterSessionID)
}

func (r *SQLRepository) summaryRows(ctx context.Context, userID int64, limit int, after *int64) ([]Summary, error) {
	if limit < 1 || limit > 200 {
		return nil, ErrInvalidCursor
	}
	var rows []struct {
		SessionID                  int64        `db:"session_id"`
		LastMessageID              int64        `db:"last_message_id"`
		Content                    string       `db:"content"`
		Kind                       int64        `db:"message_type"`
		CreatedTime                time.Time    `db:"created_time"`
		Unread                     int64        `db:"unread"`
		LastReadMessageID          int64        `db:"last_read_message_id"`
		LastReadMessageCreatedTime sql.NullTime `db:"last_read_message_created_time"`
		UnreadMessageCount         int64        `db:"unread_message_count"`
	}
	// One statement gives a consistent snapshot of count, cursor and latest
	// position. Read ordering is History's (created_time,message_id), never
	// offline_sequence. A user's own outgoing messages do not count as unread.
	query := `
SELECT us.session_id,m.message_id AS last_message_id,COALESCE(cr.content,m.content) AS content,COALESCE(cr.message_type,m.type) AS message_type,m.created_time,
 (SELECT COUNT(*) FROM message u WHERE u.session_id=us.session_id AND u.offline_sequence>us.last_ack_offline_sequence) AS unread,
 us.last_read_message_id,us.last_read_message_created_time,
 (SELECT COUNT(*) FROM message u WHERE u.session_id=us.session_id AND u.sender_id<>us.user_id
  AND (us.last_read_message_created_time IS NULL OR u.created_time>us.last_read_message_created_time
   OR (u.created_time=us.last_read_message_created_time AND u.message_id>us.last_read_message_id))) AS unread_message_count
FROM user_session us JOIN session s ON s.session_id=us.session_id AND s.status=0
JOIN message m ON m.message_id=(SELECT x.message_id FROM message x WHERE x.session_id=us.session_id ORDER BY x.created_time DESC,x.message_id DESC LIMIT 1)
LEFT JOIN chat_revision cr ON cr.message_id=m.message_id
WHERE us.user_id=? AND us.status=0`
	args := []any{userID}
	if after != nil {
		// Stable membership identity ordering: incoming messages cannot reorder
		// subsequent pages while the client is collecting all its summaries.
		query += ` AND us.session_id>? ORDER BY us.session_id LIMIT ?`
		args = append(args, *after, limit)
	} else {
		query += ` ORDER BY m.created_time DESC,m.message_id DESC LIMIT ?`
		args = append(args, limit)
	}
	err := r.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	result := make([]Summary, 0, len(rows))
	for _, row := range rows {
		value := Summary{SessionID: row.SessionID, LastMessageID: row.LastMessageID, Content: chatmsg.Preview(row.Kind, row.Content), CreatedTime: row.CreatedTime.UTC(), Unread: row.Unread, LastReadMessageID: row.LastReadMessageID, UnreadMessageCount: row.UnreadMessageCount}
		if row.LastReadMessageCreatedTime.Valid {
			created := row.LastReadMessageCreatedTime.Time.UTC()
			value.LastReadMessageCreatedTime = &created
		}
		result = append(result, value)
	}
	return result, nil
}

func (r *SQLRepository) InsertNotification(ctx context.Context, value event.NotificationPayload) (bool, error) {
	result, err := r.conn.ExecCtx(ctx, `INSERT INTO system_notification(id,message_id,receiver_id,type,content,is_read,created_time,updated_time) VALUES(?,?,?,?,CAST(? AS JSON),0,?,UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE message_id=message_id`, value.NotificationID, value.MessageID, value.ReceiverID, value.Type, value.Content, value.CreatedTime.UTC())
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (r *SQLRepository) UnreadNotifications(ctx context.Context, userID int64, offset, limit int) ([]generated.SystemNotification, error) {
	if offset < 0 || limit < 1 || limit > 100 {
		return nil, ErrInvalidCursor
	}
	var rows []generated.SystemNotification
	err := r.conn.QueryRowsCtx(ctx, &rows, `SELECT id,message_id,receiver_id,type,content,is_read,created_time,updated_time FROM system_notification WHERE receiver_id=? AND is_read=0 ORDER BY created_time DESC,id DESC LIMIT ? OFFSET ?`, userID, limit, offset)
	return rows, err
}
func (r *SQLRepository) UnreadNotificationCount(ctx context.Context, userID int64) (int64, error) {
	var count int64
	err := r.conn.QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM system_notification WHERE receiver_id=? AND is_read=0`, userID)
	return count, err
}
func (r *SQLRepository) MarkNotification(ctx context.Context, userID int64, ids []int64) (int64, error) {
	if len(ids) < 1 || len(ids) > 100 {
		return 0, ErrInvalidCursor
	}
	marks := make([]string, len(ids))
	args := []any{userID}
	for i, id := range ids {
		if id <= 0 {
			return 0, ErrInvalidCursor
		}
		marks[i] = "?"
		args = append(args, id)
	}
	result, err := r.conn.ExecCtx(ctx, `UPDATE system_notification SET is_read=1,updated_time=UTC_TIMESTAMP(3) WHERE receiver_id=? AND is_read=0 AND id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (r *SQLRepository) MarkAllNotifications(ctx context.Context, userID int64) (int64, error) {
	result, err := r.conn.ExecCtx(ctx, `UPDATE system_notification SET is_read=1,updated_time=UTC_TIMESTAMP(3) WHERE receiver_id=? AND is_read=0`, userID)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// Project is applied after combining Redis and SQL rows. The cache stores the
// immutable event, so an unavailable projection must fail closed, even on hits.
func (r *SQLRepository) Project(ctx context.Context, sessionID int64, rows []generated.Message) error {
	if len(rows) == 0 {
		return nil
	}
	args := make([]any, 1, len(rows)+1)
	args[0] = sessionID
	for _, row := range rows {
		args = append(args, row.MessageId)
	}
	var changes []struct {
		ID      int64  `db:"message_id"`
		Type    int64  `db:"message_type"`
		Content string `db:"content"`
	}
	if err := r.conn.QueryRowsCtx(ctx, &changes, `SELECT message_id,message_type,content FROM chat_revision WHERE session_id=? AND message_id IN (`+strings.Repeat("?,", len(rows)-1)+"?)", args...); err != nil {
		return err
	}
	if len(changes) == 0 {
		return nil
	}
	// Apply to every copy, including overlaps between cold and cached rows.
	positions := make(map[int64]int, len(changes))
	for i, patch := range changes {
		positions[patch.ID] = i
	}
	for i, row := range rows {
		if j, ok := positions[row.MessageId]; ok {
			rows[i].Type, rows[i].Content = changes[j].Type, changes[j].Content
		}
	}
	return nil
}
