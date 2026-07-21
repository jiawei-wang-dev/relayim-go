package txctx

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	ErrNilContext    = errors.New("txctx: context is nil")
	ErrNilConnection = errors.New("txctx: sql connection is nil")
	ErrNilCallback   = errors.New("txctx: transaction callback is nil")
)

type sessionKey struct{}

func GetSession(ctx context.Context) sqlx.Session {
	if ctx == nil {
		return nil
	}
	session, _ := ctx.Value(sessionKey{}).(sqlx.Session)
	return session
}

func WithTransaction(ctx context.Context, conn sqlx.SqlConn, fn func(context.Context) error) error {
	if ctx == nil {
		return ErrNilContext
	}
	if conn == nil {
		return ErrNilConnection
	}
	if fn == nil {
		return ErrNilCallback
	}
	if GetSession(ctx) != nil {
		return fn(ctx)
	}

	return conn.TransactCtx(ctx, func(txContext context.Context, session sqlx.Session) error {
		return fn(context.WithValue(txContext, sessionKey{}, session))
	})
}
