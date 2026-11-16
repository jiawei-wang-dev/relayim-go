package message

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/messagecursor"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	ErrReceiptMessageNotFound = errors.New("receipt message does not exist")
	ErrReceiptSessionMismatch = errors.New("receipt message does not belong to session")
	ErrDeliveryAckUnsupported = errors.New("delivery ACK supports single chat only")
	ErrDeliveryAckForbidden   = errors.New("delivery ACK user is not the message receiver")
	ErrReadAckForbidden       = errors.New("read ACK user is not an active session member")
	ErrReadAckUnsupported     = errors.New("read ACK supports single and group chat only")
)

type DeliveryReceipt struct {
	MessageID, SessionID, SenderID, ReceiverUserID int64
	DeliveredAt                                    time.Time
}

type ReadCursor struct {
	MessageID, SessionID, ReaderUserID, PeerUserID int64
	MessageCreatedAt, ReadAt                       time.Time
	SessionType                                    int32
}

type ReceiptStore interface {
	RecordDelivery(context.Context, event.DeliveryAckPayload) (DeliveryReceipt, error)
	AdvanceRead(context.Context, event.ReadAckPayload) (ReadCursor, error)
}

type receiptMessage struct {
	MessageID   int64         `db:"message_id"`
	SenderID    int64         `db:"sender_id"`
	ReceiverID  sql.NullInt64 `db:"receiver_id"`
	SessionID   int64         `db:"session_id"`
	SessionType int32         `db:"session_type"`
	CreatedTime time.Time     `db:"created_time"`
}

type SQLReceiptStore struct{ conn sqlx.SqlConn }

func NewSQLReceiptStore(conn sqlx.SqlConn) (*SQLReceiptStore, error) {
	if conn == nil {
		return nil, errors.New("receipt store connection is required")
	}
	return &SQLReceiptStore{conn: conn}, nil
}

func (s *SQLReceiptStore) executor(ctx context.Context) sqlx.Session {
	if session := txctx.GetSession(ctx); session != nil {
		return session
	}
	return s.conn
}

func (s *SQLReceiptStore) findMessage(ctx context.Context, messageID int64) (receiptMessage, error) {
	var message receiptMessage
	err := s.executor(ctx).QueryRowCtx(ctx, &message, `SELECT message_id,sender_id,receiver_id,session_id,session_type,created_time FROM message WHERE message_id=? LIMIT 1`, messageID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return receiptMessage{}, ErrReceiptMessageNotFound
	}
	return message, err
}

func (s *SQLReceiptStore) RecordDelivery(ctx context.Context, ack event.DeliveryAckPayload) (DeliveryReceipt, error) {
	message, err := s.findMessage(ctx, ack.MessageID)
	if err != nil {
		return DeliveryReceipt{}, err
	}
	if message.SessionID != ack.SessionID {
		return DeliveryReceipt{}, ErrReceiptSessionMismatch
	}
	if message.SessionType != 0 {
		return DeliveryReceipt{}, ErrDeliveryAckUnsupported
	}
	if !message.ReceiverID.Valid || message.ReceiverID.Int64 != ack.ReceiverUserID || message.SenderID == ack.ReceiverUserID {
		return DeliveryReceipt{}, ErrDeliveryAckForbidden
	}
	_, err = s.conn.ExecCtx(ctx, `INSERT INTO message_delivery_receipt (message_id,receiver_user_id,delivered_at) VALUES (?,?,?) ON DUPLICATE KEY UPDATE message_id=VALUES(message_id)`, ack.MessageID, ack.ReceiverUserID, ack.AcknowledgedAt.UTC())
	if err != nil {
		return DeliveryReceipt{}, fmt.Errorf("persist delivery receipt: %w", err)
	}
	var stored struct {
		DeliveredAt time.Time `db:"delivered_at"`
	}
	if err = s.conn.QueryRowCtx(ctx, &stored, `SELECT delivered_at FROM message_delivery_receipt WHERE message_id=? AND receiver_user_id=?`, ack.MessageID, ack.ReceiverUserID); err != nil {
		return DeliveryReceipt{}, fmt.Errorf("load delivery receipt: %w", err)
	}
	return DeliveryReceipt{MessageID: ack.MessageID, SessionID: ack.SessionID, SenderID: message.SenderID, ReceiverUserID: ack.ReceiverUserID, DeliveredAt: stored.DeliveredAt.UTC()}, nil
}

func (s *SQLReceiptStore) AdvanceRead(ctx context.Context, ack event.ReadAckPayload) (ReadCursor, error) {
	message, err := s.findMessage(ctx, ack.MessageID)
	if err != nil {
		return ReadCursor{}, err
	}
	if message.SessionID != ack.SessionID {
		return ReadCursor{}, ErrReceiptSessionMismatch
	}
	if message.SessionType != 0 && message.SessionType != 1 {
		return ReadCursor{}, ErrReadAckUnsupported
	}
	cursor := ReadCursor{MessageID: message.MessageID, SessionID: message.SessionID, ReaderUserID: ack.ReaderUserID, MessageCreatedAt: message.CreatedTime.UTC(), ReadAt: ack.AcknowledgedAt.UTC(), SessionType: message.SessionType}
	if message.SessionType == 0 {
		switch {
		case message.SenderID == ack.ReaderUserID && message.ReceiverID.Valid:
			cursor.PeerUserID = message.ReceiverID.Int64
		case message.ReceiverID.Valid && message.ReceiverID.Int64 == ack.ReaderUserID:
			cursor.PeerUserID = message.SenderID
		default:
			return ReadCursor{}, ErrReadAckForbidden
		}
	}
	err = txctx.WithTransaction(ctx, s.conn, func(txCtx context.Context) error {
		var current struct {
			MessageID        int64        `db:"last_read_message_id"`
			MessageCreatedAt sql.NullTime `db:"last_read_message_created_time"`
			ReadAt           sql.NullTime `db:"last_read_time"`
		}
		err := s.executor(txCtx).QueryRowCtx(txCtx, &current, `SELECT last_read_message_id,last_read_message_created_time,last_read_time FROM user_session WHERE user_id=? AND session_id=? AND status=0 FOR UPDATE`, ack.ReaderUserID, ack.SessionID)
		if errors.Is(err, sqlx.ErrNotFound) {
			return ErrReadAckForbidden
		}
		if err != nil {
			return err
		}
		if current.MessageID > 0 && !current.MessageCreatedAt.Valid {
			return errors.New("stored read cursor is inconsistent")
		}
		if current.MessageID > 0 && !messagecursor.After(message.CreatedTime, message.MessageID, current.MessageCreatedAt.Time, current.MessageID) {
			cursor.MessageID = current.MessageID
			cursor.MessageCreatedAt = current.MessageCreatedAt.Time.UTC()
			if current.ReadAt.Valid {
				cursor.ReadAt = current.ReadAt.Time.UTC()
			}
			return nil
		}
		_, err = s.executor(txCtx).ExecCtx(txCtx, `UPDATE user_session SET last_read_message_id=?,last_read_message_created_time=?,last_read_time=?,updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND session_id=? AND status=0`, message.MessageID, message.CreatedTime.UTC(), ack.AcknowledgedAt.UTC(), ack.ReaderUserID, ack.SessionID)
		return err
	})
	if err != nil {
		return ReadCursor{}, err
	}
	return cursor, nil
}

type ReceiptHandler struct {
	store  ReceiptStore
	routes RouteResolver
	stream DeliveryStream
	dlq    DeadLetterRecorder
}

func NewReceiptHandler(store ReceiptStore, routes RouteResolver, stream DeliveryStream, dlq DeadLetterRecorder) (*ReceiptHandler, error) {
	if store == nil || routes == nil || stream == nil || dlq == nil {
		return nil, errors.New("receipt handler dependencies are required")
	}
	return &ReceiptHandler{store: store, routes: routes, stream: stream, dlq: dlq}, nil
}

func (h *ReceiptHandler) Handle(ctx context.Context, payload []byte) error {
	eventType, err := event.DecodeEventType(payload)
	if err != nil {
		return h.reject(ctx, payload, "", "INVALID_ACK_EVENT")
	}
	switch eventType {
	case event.DeliveryAckEventType:
		value, decodeErr := event.DecodeDeliveryAck(payload)
		if decodeErr != nil {
			return h.reject(ctx, payload, eventType, "INVALID_DELIVERY_ACK")
		}
		receipt, storeErr := h.store.RecordDelivery(ctx, value.Payload)
		if storeErr != nil {
			if code, permanent := receiptBusinessError(storeErr); permanent {
				return h.rejectBusiness(ctx, payload, eventType, "deliver_ack", code, value.Payload.ReceiverUserID, value.Payload.SessionID, value.Payload.MessageID)
			}
			return storeErr
		}
		notification, encodeErr := event.EncodeDeliveryAckNotification(receipt.MessageID, receipt.SessionID, receipt.DeliveredAt)
		if encodeErr != nil {
			return encodeErr
		}
		h.notifyOnline(ctx, receipt.SenderID, receipt.MessageID, notification)
		return h.notifyResult(ctx, "deliver_ack", true, "", receipt.ReceiverUserID, receipt.SessionID, receipt.MessageID)
	case event.ReadAckEventType:
		value, decodeErr := event.DecodeReadAck(payload)
		if decodeErr != nil {
			return h.reject(ctx, payload, eventType, "INVALID_READ_ACK")
		}
		cursor, storeErr := h.store.AdvanceRead(ctx, value.Payload)
		if storeErr != nil {
			if code, permanent := receiptBusinessError(storeErr); permanent {
				return h.rejectBusiness(ctx, payload, eventType, "read_ack", code, value.Payload.ReaderUserID, value.Payload.SessionID, value.Payload.MessageID)
			}
			return storeErr
		}
		if cursor.SessionType == 0 {
			notification, encodeErr := event.EncodeReadAckNotification(cursor.SessionID, cursor.MessageID, cursor.ReaderUserID, cursor.ReadAt, cursor.MessageCreatedAt)
			if encodeErr != nil {
				return encodeErr
			}
			h.notifyOnline(ctx, cursor.PeerUserID, cursor.MessageID, notification)
		}
		// Correlate the result with the requested position, even when an old
		// request leaves a newer stored cursor unchanged.
		return h.notifyResult(ctx, "read_ack", true, "", cursor.ReaderUserID, cursor.SessionID, value.Payload.MessageID)
	default:
		return h.reject(ctx, payload, eventType, "UNSUPPORTED_ACK_EVENT")
	}
}

func (h *ReceiptHandler) notifyResult(ctx context.Context, ackType string, success bool, code string, userID, sessionID, messageID int64) error {
	payload, err := event.EncodeAckResultNotification(ackType, success, code, sessionID, messageID)
	if err != nil {
		return err
	}
	h.notifyOnline(ctx, userID, messageID, payload)
	return nil
}

func (h *ReceiptHandler) rejectBusiness(ctx context.Context, payload []byte, eventType, ackType, code string, userID, sessionID, messageID int64) error {
	if err := h.notifyResult(ctx, ackType, false, code, userID, sessionID, messageID); err != nil {
		return err
	}
	return h.reject(ctx, payload, eventType, code)
}

func receiptBusinessError(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrReceiptMessageNotFound):
		return "MESSAGE_NOT_FOUND", true
	case errors.Is(err, ErrReceiptSessionMismatch):
		return "SESSION_MISMATCH", true
	case errors.Is(err, ErrDeliveryAckUnsupported):
		return "DELIVERY_ACK_UNSUPPORTED", true
	case errors.Is(err, ErrDeliveryAckForbidden):
		return "DELIVERY_ACK_FORBIDDEN", true
	case errors.Is(err, ErrReadAckForbidden):
		return "READ_ACK_FORBIDDEN", true
	case errors.Is(err, ErrReadAckUnsupported):
		return "READ_ACK_UNSUPPORTED", true
	default:
		return "", false
	}
}

func (h *ReceiptHandler) notify(ctx context.Context, userID, messageID int64, payload []byte) error {
	route, online, err := h.routes.Resolve(ctx, userID)
	if err != nil {
		return err
	}
	if !online {
		return nil
	}
	return h.stream.Add(ctx, Delivery{MessageID: messageID, UserID: userID, NodeID: route.NodeID, ConnectionID: route.ConnectionID, EventJSON: string(payload)})
}

func (h *ReceiptHandler) notifyOnline(ctx context.Context, userID, messageID int64, payload []byte) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := h.notify(ctx, userID, messageID, payload); err != nil {
		// History recovers committed receipt state. A failed online push
		// must not hold the shared Store Consumer on this Kafka offset.
		slog.WarnContext(ctx, "receipt notification unavailable", "message_id", messageID)
	}
}

func (h *ReceiptHandler) reject(ctx context.Context, payload []byte, eventType, code string) error {
	if eventType == "" {
		eventType = "relayim.message.ack.unknown"
	}
	return h.dlq.Record(ctx, DeadLetter{Source: "message-receipt", Topic: event.MessageTopic, Group: event.StoreConsumerGroup, EventType: eventType, EventVersion: event.ReceiptEventVersion, ErrorCode: code, ErrorMessage: "message receipt event rejected", Payload: payload})
}
