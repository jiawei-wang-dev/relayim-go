package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	redis "github.com/redis/go-redis/v9"
)

var ErrLoginLimited = errors.New("login attempts are temporarily limited")

type LoginLimiter interface {
	Check(context.Context, string) error
	Failure(context.Context, string) error
	Success(context.Context, string) error
}
type RedisLoginLimiter struct {
	client  redis.UniversalClient
	prefix  string
	maximum int
	window  time.Duration
}

func NewRedisLoginLimiter(client redis.UniversalClient, keys KeyBuilder, maximum int, window time.Duration) (*RedisLoginLimiter, error) {
	if client == nil || keys.namespace == "" || maximum < 1 || maximum > 100 || window < time.Minute || window > 24*time.Hour {
		return nil, errors.New("login limiter configuration is invalid")
	}
	return &RedisLoginLimiter{client: client, prefix: keys.namespace + ":login_failure:", maximum: maximum, window: window}, nil
}
func (l *RedisLoginLimiter) key(account string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(account))))
	return l.prefix + hex.EncodeToString(sum[:])
}
func (l *RedisLoginLimiter) Check(ctx context.Context, account string) error {
	count, err := l.client.Get(ctx, l.key(account)).Int()
	if errors.Is(err, redis.Nil) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read login failure limit: %w", err)
	}
	if count >= l.maximum {
		return ErrLoginLimited
	}
	return nil
}

const failureLua = `local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end; return n`

func (l *RedisLoginLimiter) Failure(ctx context.Context, account string) error {
	count, err := l.client.Eval(ctx, failureLua, []string{l.key(account)}, l.window.Milliseconds()).Int()
	if err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if count >= l.maximum {
		return ErrLoginLimited
	}
	return nil
}
func (l *RedisLoginLimiter) Success(ctx context.Context, account string) error {
	if err := l.client.Del(ctx, l.key(account)).Err(); err != nil {
		return fmt.Errorf("clear login failures: %w", err)
	}
	return nil
}

type memoryAttempt struct {
	count   int
	expires time.Time
}
type MemoryLoginLimiter struct {
	mu      sync.Mutex
	maximum int
	window  time.Duration
	now     func() time.Time
	values  map[string]memoryAttempt
}

func NewMemoryLoginLimiter(maximum int, window time.Duration) *MemoryLoginLimiter {
	return &MemoryLoginLimiter{maximum: maximum, window: window, now: time.Now, values: map[string]memoryAttempt{}}
}
func (l *MemoryLoginLimiter) Check(_ context.Context, account string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	item := l.values[account]
	if !item.expires.After(l.now()) {
		delete(l.values, account)
		return nil
	}
	if item.count >= l.maximum {
		return ErrLoginLimited
	}
	return nil
}
func (l *MemoryLoginLimiter) Failure(_ context.Context, account string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	item := l.values[account]
	if !item.expires.After(l.now()) {
		item = memoryAttempt{expires: l.now().Add(l.window)}
	}
	item.count++
	l.values[account] = item
	if item.count >= l.maximum {
		return ErrLoginLimited
	}
	return nil
}
func (l *MemoryLoginLimiter) Success(_ context.Context, account string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.values, account)
	return nil
}
