package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var ErrDuplicateAccount = errors.New("email or phone is already registered")

type User struct {
	UserID       int64          `db:"user_id"`
	Phone        sql.NullString `db:"phone"`
	Email        sql.NullString `db:"email"`
	PasswordHash string         `db:"password"`
	Nickname     string         `db:"nickname"`
	Avatar       sql.NullString `db:"avatar"`
	Gender       int64          `db:"gender"`
	Description  sql.NullString `db:"description"`
	State        int64          `db:"state"`
	CreatedTime  time.Time      `db:"created_time"`
	UpdatedTime  time.Time      `db:"updated_time"`
}

type BalanceLog struct {
	ID          int64         `db:"balance_log_id"`
	UserID      int64         `db:"user_id"`
	Amount      int64         `db:"amount"`
	Type        int64         `db:"type"`
	RelatedID   sql.NullInt64 `db:"related_id"`
	CreatedTime time.Time     `db:"created_time"`
}
type BalancePage struct {
	Items           []BalanceLog
	NextCreatedTime time.Time
	NextID          int64
}

type Repository interface {
	FindByAccount(context.Context, string) (*User, error)
	FindByID(context.Context, int64) (*User, error)
	CreateUserAndBalance(context.Context, *User) error
	UpdatePassword(context.Context, int64, string) error
	UpdateAvatar(context.Context, int64, string) error
	GetBalance(context.Context, int64) (int64, error)
	ListBalanceLogs(context.Context, int64, time.Time, int64, int) (BalancePage, error)
	Ping(context.Context) error
}

type Store struct{ conn sqlx.SqlConn }

func NewStore(conn sqlx.SqlConn) (*Store, error) {
	if conn == nil {
		return nil, errors.New("user model connection is nil")
	}
	return &Store{conn}, nil
}
func (s *Store) executor(ctx context.Context) sqlx.Session {
	if session := txctx.GetSession(ctx); session != nil {
		return session
	}
	return s.conn
}

const userColumns = "user_id, phone, email, password, nickname, avatar, gender, description, state, created_time, updated_time"

func (s *Store) FindByAccount(ctx context.Context, account string) (*User, error) {
	var user User
	err := s.executor(ctx).QueryRowCtx(ctx, &user, "SELECT "+userColumns+" FROM `user` WHERE is_delete = 0 AND (email = ? OR phone = ?) LIMIT 1", account, account)
	if err != nil {
		return nil, err
	}
	return &user, nil
}
func (s *Store) FindByID(ctx context.Context, userID int64) (*User, error) {
	var user User
	err := s.executor(ctx).QueryRowCtx(ctx, &user, "SELECT "+userColumns+" FROM `user` WHERE user_id = ? AND is_delete = 0 LIMIT 1", userID)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *Store) CreateUserAndBalance(ctx context.Context, user *User) error {
	if user == nil {
		return errors.New("user is nil")
	}
	err := txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		_, err := s.executor(tx).ExecCtx(tx, `INSERT INTO user
(user_id, phone, email, password, nickname, avatar, gender, description, state, role, created_time, updated_time, is_delete)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 0)`, user.UserID, user.Phone, user.Email, user.PasswordHash, user.Nickname, user.Avatar, user.Gender, user.Description, user.State, user.CreatedTime.UTC(), user.UpdatedTime.UTC())
		if err != nil {
			return classifyDuplicate(err)
		}
		if _, err = s.executor(tx).ExecCtx(tx, `INSERT INTO user_balance (user_id, balance, created_time, updated_time) VALUES (?, 0, ?, ?)`, user.UserID, user.CreatedTime.UTC(), user.UpdatedTime.UTC()); err != nil {
			return fmt.Errorf("create initial balance: %w", err)
		}
		return nil
	})
	return err
}
func classifyDuplicate(err error) error {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return ErrDuplicateAccount
	}
	return err
}
func (s *Store) UpdatePassword(ctx context.Context, userID int64, hash string) error {
	result, err := s.executor(ctx).ExecCtx(ctx, "UPDATE user SET password = ?, updated_time = UTC_TIMESTAMP(3) WHERE user_id = ? AND is_delete = 0", hash, userID)
	return requireOne(result, err, "update password")
}
func (s *Store) UpdateAvatar(ctx context.Context, userID int64, avatar string) error {
	result, err := s.executor(ctx).ExecCtx(ctx, "UPDATE user SET avatar = ?, updated_time = UTC_TIMESTAMP(3) WHERE user_id = ? AND is_delete = 0", avatar, userID)
	return requireOne(result, err, "update avatar")
}
func requireOne(result sql.Result, err error, operation string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return sqlx.ErrNotFound
	}
	return nil
}
func (s *Store) GetBalance(ctx context.Context, userID int64) (int64, error) {
	var balance int64
	err := s.executor(ctx).QueryRowCtx(ctx, &balance, "SELECT balance FROM user_balance WHERE user_id = ?", userID)
	return balance, err
}
func (s *Store) ListBalanceLogs(ctx context.Context, userID int64, before time.Time, beforeID int64, limit int) (BalancePage, error) {
	if limit < 1 || limit > 100 {
		return BalancePage{}, errors.New("balance page size must be between 1 and 100")
	}
	if before.IsZero() {
		before = time.Date(9999, time.December, 31, 23, 59, 59, 999000000, time.UTC)
		beforeID = 1 << 62
	}
	var rows []BalanceLog
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `SELECT balance_log_id, user_id, amount, type, related_id, created_time FROM balance_log
WHERE user_id = ? AND (created_time < ? OR (created_time = ? AND balance_log_id < ?))
ORDER BY created_time DESC, balance_log_id DESC LIMIT ?`, userID, before.UTC(), before.UTC(), beforeID, limit)
	if err != nil {
		return BalancePage{}, err
	}
	page := BalancePage{Items: rows}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		page.NextCreatedTime = last.CreatedTime
		page.NextID = last.ID
	}
	return page, nil
}
func (s *Store) Ping(ctx context.Context) error {
	db, err := s.conn.RawDB()
	if err != nil {
		return fmt.Errorf("get user database: %w", err)
	}
	return db.PingContext(ctx)
}

var _ Repository = (*Store)(nil)
