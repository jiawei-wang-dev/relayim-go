package redpacket

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

const (
	StatusActive int64 = iota
	StatusCompleted
	StatusExpired
)
const (
	TypeNormal int32 = iota
	TypeLucky
)
const (
	BalanceSend    int64 = 10
	BalanceReceive int64 = 11
	BalanceRefund  int64 = 12
)

var (
	ErrInvalidRequest      = errors.New("invalid red packet request")
	ErrInsufficientBalance = errors.New("insufficient balance")
	ErrRedPacketNotFound   = errors.New("red packet not found")
	ErrRedPacketClosed     = errors.New("red packet is closed")
	ErrSettlementConflict  = errors.New("red packet settlement conflict")
	ErrOutboxNotTerminal   = errors.New("red packet outbox is not terminal")
)

type IDGenerator interface{ NextID() int64 }
type SendRequest struct {
	SenderID, SessionID, ReceiverID int64
	SessionType                     int32
	ClientRequestID                 string
	Wrapper                         string
	Kind                            int32
	TotalAmount                     int64
	TotalCount                      int
	ExpiresTime                     time.Time
}
type SendResult struct {
	RedPacketID, MessageID int64
	Created                bool
}
type Packet struct {
	RedPacketID    int64     `db:"red_packet_id"`
	SenderID       int64     `db:"sender_id"`
	SessionID      int64     `db:"session_id"`
	MessageID      int64     `db:"message_id"`
	TotalAmount    int64     `db:"total_amount"`
	ReceivedAmount int64     `db:"received_amount"`
	RefundedAmount int64     `db:"refunded_amount"`
	Version        int64     `db:"version"`
	SessionType    int32     `db:"session_type"`
	Kind           int32     `db:"red_packet_type"`
	TotalCount     int       `db:"total_count"`
	ReceivedCount  int       `db:"received_count"`
	Wrapper        string    `db:"red_packet_wrapper_text"`
	Status         int64     `db:"status"`
	ExpiresTime    time.Time `db:"expires_time"`
	CreatedTime    time.Time `db:"created_time"`
}
type ReceiveRecord struct {
	ReceiverID int64     `db:"receiver_id"`
	Amount     int64     `db:"amount"`
	ReceivedAt time.Time `db:"received_at"`
}
type Store struct {
	conn sqlx.SqlConn
	ids  IDGenerator
	now  func() time.Time
}

func NewStore(conn sqlx.SqlConn, ids IDGenerator) (*Store, error) {
	if conn == nil || ids == nil {
		return nil, errors.New("red packet store dependencies are required")
	}
	return &Store{conn: conn, ids: ids, now: time.Now}, nil
}
func (s *Store) executor(ctx context.Context) sqlx.Session {
	if session := txctx.GetSession(ctx); session != nil {
		return session
	}
	return s.conn
}
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.conn.QueryRowCtx(ctx, &one, "SELECT 1")
}
func (s *Store) Authorize(ctx context.Context, userID, sessionID int64) error {
	var count int
	if err := s.executor(ctx).QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM user_session WHERE user_id=? AND session_id=? AND status=0`, userID, sessionID); err != nil {
		return err
	}
	if count != 1 {
		return ErrInvalidRequest
	}
	return nil
}

func (s *Store) Send(ctx context.Context, request SendRequest, amounts []int64) (SendResult, error) {
	if request.SenderID <= 0 || request.SessionID <= 0 || request.ClientRequestID == "" || len(request.ClientRequestID) > 64 || request.TotalAmount <= 0 || request.TotalCount < 1 || len(amounts) != request.TotalCount || request.ExpiresTime.IsZero() || (request.Kind != TypeNormal && request.Kind != TypeLucky) || (request.SessionType != 0 && request.SessionType != 1) || (request.SessionType == 0 && (request.ReceiverID <= 0 || request.ReceiverID == request.SenderID)) || (request.SessionType == 1 && request.ReceiverID != 0) {
		return SendResult{}, ErrInvalidRequest
	}
	var allocated int64
	for _, amount := range amounts {
		if amount <= 0 || allocated > request.TotalAmount-amount {
			return SendResult{}, ErrInvalidRequest
		}
		allocated += amount
	}
	if allocated != request.TotalAmount {
		return SendResult{}, ErrInvalidRequest
	}
	if existing, err := s.findByRequest(ctx, request.SenderID, request.ClientRequestID); err == nil {
		return SendResult{RedPacketID: existing.RedPacketID, MessageID: existing.MessageID}, nil
	} else if !errors.Is(err, sqlx.ErrNotFound) {
		return SendResult{}, err
	}
	redPacketID, messageID, outboxID, ledgerID := s.ids.NextID(), s.ids.NextID(), s.ids.NextID(), s.ids.NextID()
	created := s.now().UTC()
	messagePayload := event.MessagePayload{MessageID: messageID, ClientMessageID: request.ClientRequestID, SessionID: request.SessionID, SessionType: request.SessionType, SenderID: request.SenderID, ReceiverID: request.ReceiverID, MessageType: 3, Content: fmt.Sprintf(`{"redPacketId":"%d","redPacketWrapperText":%q}`, redPacketID, request.Wrapper), CreatedTime: created}
	messageEvent := event.NewMessage(strconv.FormatInt(outboxID, 10), request.ClientRequestID, request.ClientRequestID, created, messagePayload)
	if err := messageEvent.Validate(); err != nil {
		return SendResult{}, fmt.Errorf("validate red packet message event: %w", err)
	}
	outboxPayload, err := json.Marshal(event.RedPacketOutboxPayload{RedPacketID: redPacketID, ExpiresTime: request.ExpiresTime.UTC(), Amounts: amounts, Message: messageEvent})
	if err != nil {
		return SendResult{}, err
	}
	err = txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		var membership int
		if err := s.executor(tx).QueryRowCtx(tx, &membership, `SELECT COUNT(*) FROM user_session WHERE user_id=? AND session_id=? AND status=0`, request.SenderID, request.SessionID); err != nil {
			return err
		}
		if membership != 1 {
			return ErrInvalidRequest
		}
		if request.SessionType == 0 {
			if err := s.executor(tx).QueryRowCtx(tx, &membership, `SELECT COUNT(*) FROM user_session WHERE user_id=? AND session_id=? AND status=0`, request.ReceiverID, request.SessionID); err != nil {
				return err
			}
			if membership != 1 {
				return ErrInvalidRequest
			}
		}
		result, err := s.executor(tx).ExecCtx(tx, `UPDATE user_balance SET balance=balance-?,updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND balance>=?`, request.TotalAmount, request.SenderID, request.TotalAmount)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrInsufficientBalance
		}
		_, err = s.executor(tx).ExecCtx(tx, `INSERT INTO red_packet(red_packet_id,sender_id,client_request_id,message_id,session_id,session_type,red_packet_wrapper_text,red_packet_type,total_amount,total_count,status,version,expires_time,created_time,updated_time) VALUES(?,?,?,?,?,?,?,?,?,?,0,0,?,?,?)`, redPacketID, request.SenderID, request.ClientRequestID, messageID, request.SessionID, request.SessionType, request.Wrapper, request.Kind, request.TotalAmount, request.TotalCount, request.ExpiresTime.UTC(), created, created)
		if err != nil {
			return err
		}
		if _, err = s.executor(tx).ExecCtx(tx, `INSERT INTO balance_log(balance_log_id,user_id,amount,type,related_id,created_time,updated_time) VALUES(?,?,?,?,?,?,?)`, ledgerID, request.SenderID, -request.TotalAmount, BalanceSend, redPacketID, created, created); err != nil {
			return err
		}
		_, err = s.executor(tx).ExecCtx(tx, `INSERT INTO outbox_event(event_id,aggregate_type,aggregate_id,event_type,event_version,payload,status,retry_count,next_retry_at,created_time,updated_time) VALUES(?,'redpacket',?,?,1,?,0,0,?,?,?)`, outboxID, strconv.FormatInt(redPacketID, 10), event.RedPacketCreatedType, outboxPayload, created, created, created)
		return err
	})
	if err != nil {
		var duplicate *mysql.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			existing, findErr := s.findByRequest(ctx, request.SenderID, request.ClientRequestID)
			if findErr == nil {
				return SendResult{RedPacketID: existing.RedPacketID, MessageID: existing.MessageID}, nil
			}
		}
		return SendResult{}, err
	}
	return SendResult{RedPacketID: redPacketID, MessageID: messageID, Created: true}, nil
}

func (s *Store) SettleClaim(ctx context.Context, p event.RedPacketClaimedPayload) error {
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		var packet struct {
			RedPacketID    int64     `db:"red_packet_id"`
			SenderID       int64     `db:"sender_id"`
			SessionID      int64     `db:"session_id"`
			MessageID      int64     `db:"message_id"`
			TotalAmount    int64     `db:"total_amount"`
			TotalCount     int       `db:"total_count"`
			ReceivedAmount int64     `db:"received_amount"`
			ReceivedCount  int       `db:"received_count"`
			RefundedAmount int64     `db:"refunded_amount"`
			Status         int64     `db:"status"`
			Version        int64     `db:"version"`
			ExpiresTime    time.Time `db:"expires_time"`
			CreatedTime    time.Time `db:"created_time"`
		}
		if err := s.executor(tx).QueryRowCtx(tx, &packet, `SELECT red_packet_id,sender_id,session_id,message_id,total_amount,total_count,received_amount,received_count,refunded_amount,status,version,expires_time,created_time FROM red_packet WHERE red_packet_id=? FOR UPDATE`, p.RedPacketID); err != nil {
			if errors.Is(err, sqlx.ErrNotFound) {
				return ErrRedPacketNotFound
			}
			return err
		}
		if packet.Status != StatusActive {
			var amount int64
			if err := s.executor(tx).QueryRowCtx(tx, &amount, `SELECT amount FROM red_packet_receive WHERE red_packet_id=? AND receiver_id=?`, p.RedPacketID, p.ReceiverID); err == nil && amount == p.Amount {
				return nil
			} else if err != nil && !errors.Is(err, sqlx.ErrNotFound) {
				return err
			}
			return ErrRedPacketClosed
		}
		if packet.ReceivedCount >= packet.TotalCount || packet.ReceivedAmount+p.Amount > packet.TotalAmount {
			return ErrSettlementConflict
		}
		result, err := s.executor(tx).ExecCtx(tx, `INSERT IGNORE INTO red_packet_receive(red_packet_receive_id,red_packet_id,receiver_id,amount,received_at,created_time,updated_time) VALUES(?,?,?,?,?,?,?)`, s.ids.NextID(), p.RedPacketID, p.ReceiverID, p.Amount, p.ReceivedAt.UTC(), p.ReceivedAt.UTC(), p.ReceivedAt.UTC())
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			var amount int64
			if err = s.executor(tx).QueryRowCtx(tx, &amount, `SELECT amount FROM red_packet_receive WHERE red_packet_id=? AND receiver_id=?`, p.RedPacketID, p.ReceiverID); err != nil {
				return err
			}
			if amount != p.Amount {
				return ErrSettlementConflict
			}
			return nil
		}
		if _, err = s.executor(tx).ExecCtx(tx, `UPDATE user_balance SET balance=balance+?,updated_time=UTC_TIMESTAMP(3) WHERE user_id=?`, p.Amount, p.ReceiverID); err != nil {
			return err
		}
		if _, err = s.executor(tx).ExecCtx(tx, `INSERT INTO balance_log(balance_log_id,user_id,amount,type,related_id,created_time,updated_time) VALUES(?,?,?,?,?,?,?)`, s.ids.NextID(), p.ReceiverID, p.Amount, BalanceReceive, p.RedPacketID, p.ReceivedAt.UTC(), p.ReceivedAt.UTC()); err != nil {
			return err
		}
		newCount := packet.ReceivedCount + 1
		newAmount := packet.ReceivedAmount + p.Amount
		status := StatusActive
		completed := sql.NullTime{}
		if newCount == packet.TotalCount {
			if newAmount != packet.TotalAmount {
				return ErrSettlementConflict
			}
			status = StatusCompleted
			completed = sql.NullTime{Time: p.ReceivedAt.UTC(), Valid: true}
		}
		result, err = s.executor(tx).ExecCtx(tx, `UPDATE red_packet SET received_count=?,received_amount=?,status=?,completed_time=?,version=version+1,updated_time=UTC_TIMESTAMP(3) WHERE red_packet_id=? AND status=0 AND version=?`, newCount, newAmount, status, completed, p.RedPacketID, packet.Version)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrSettlementConflict
		}
		return nil
	})
}

func (s *Store) Expire(ctx context.Context, redPacketID int64, at time.Time) (int64, error) {
	var refunded int64
	err := txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		var packet struct {
			RedPacketID    int64     `db:"red_packet_id"`
			SenderID       int64     `db:"sender_id"`
			TotalAmount    int64     `db:"total_amount"`
			TotalCount     int       `db:"total_count"`
			ReceivedAmount int64     `db:"received_amount"`
			ReceivedCount  int       `db:"received_count"`
			RefundedAmount int64     `db:"refunded_amount"`
			Status         int64     `db:"status"`
			Version        int64     `db:"version"`
			ExpiresTime    time.Time `db:"expires_time"`
		}
		if err := s.executor(tx).QueryRowCtx(tx, &packet, `SELECT red_packet_id,sender_id,total_amount,total_count,received_amount,received_count,refunded_amount,status,version,expires_time FROM red_packet WHERE red_packet_id=? FOR UPDATE`, redPacketID); err != nil {
			if errors.Is(err, sqlx.ErrNotFound) {
				return ErrRedPacketNotFound
			}
			return err
		}
		if packet.Status == StatusCompleted || packet.Status == StatusExpired {
			return nil
		}
		if packet.ExpiresTime.After(at.UTC()) {
			return ErrInvalidRequest
		}
		refunded = packet.TotalAmount - packet.ReceivedAmount
		if refunded < 0 {
			return ErrSettlementConflict
		}
		if refunded > 0 {
			if _, err := s.executor(tx).ExecCtx(tx, `UPDATE user_balance SET balance=balance+?,updated_time=UTC_TIMESTAMP(3) WHERE user_id=?`, refunded, packet.SenderID); err != nil {
				return err
			}
			if _, err := s.executor(tx).ExecCtx(tx, `INSERT INTO balance_log(balance_log_id,user_id,amount,type,related_id,created_time,updated_time) VALUES(?,?,?,?,?,?,?)`, s.ids.NextID(), packet.SenderID, refunded, BalanceRefund, redPacketID, at.UTC(), at.UTC()); err != nil {
				return err
			}
		}
		result, err := s.executor(tx).ExecCtx(tx, `UPDATE red_packet SET status=2,refunded_amount=?,expired_time=?,version=version+1,updated_time=UTC_TIMESTAMP(3) WHERE red_packet_id=? AND status=0 AND version=?`, refunded, at.UTC(), redPacketID, packet.Version)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrSettlementConflict
		}
		return nil
	})
	return refunded, err
}

func (s *Store) findByRequest(ctx context.Context, senderID int64, requestID string) (Packet, error) {
	var row struct {
		RedPacketID int64 `db:"red_packet_id"`
		MessageID   int64 `db:"message_id"`
	}
	err := s.executor(ctx).QueryRowCtx(ctx, &row, `SELECT red_packet_id,message_id FROM red_packet WHERE sender_id=? AND client_request_id=? LIMIT 1`, senderID, requestID)
	return Packet{RedPacketID: row.RedPacketID, MessageID: row.MessageID}, err
}
func (s *Store) FindPacket(ctx context.Context, id int64) (Packet, error) {
	var row Packet
	err := s.executor(ctx).QueryRowCtx(ctx, &row, `SELECT red_packet_id,sender_id,session_id,message_id,session_type,red_packet_wrapper_text,red_packet_type,total_amount,total_count,received_amount,received_count,refunded_amount,status,version,expires_time,created_time FROM red_packet WHERE red_packet_id=?`, id)
	if errors.Is(err, sqlx.ErrNotFound) {
		return row, ErrRedPacketNotFound
	}
	return row, err
}
func (s *Store) FindReceive(ctx context.Context, id, userID int64) (ReceiveRecord, error) {
	var row ReceiveRecord
	err := s.executor(ctx).QueryRowCtx(ctx, &row, `SELECT receiver_id,amount,received_at FROM red_packet_receive WHERE red_packet_id=? AND receiver_id=?`, id, userID)
	return row, err
}
func (s *Store) ListReceives(ctx context.Context, id int64, limit int) ([]ReceiveRecord, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidRequest
	}
	var rows []ReceiveRecord
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `SELECT receiver_id,amount,received_at FROM red_packet_receive WHERE red_packet_id=? ORDER BY received_at,receiver_id LIMIT ?`, id, limit)
	return rows, err
}
