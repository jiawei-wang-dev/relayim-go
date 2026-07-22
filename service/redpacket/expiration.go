package redpacket

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	redis "github.com/redis/go-redis/v9"
)

var releaseLockScript = redis.NewScript(`if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('DEL',KEYS[1]) end;return 0`)
var renewLockScript = redis.NewScript(`if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('PEXPIRE',KEYS[1],ARGV[2]) end;return 0`)

type RedisLock struct {
	client     redis.UniversalClient
	key, owner string
	ttl        time.Duration
}

func NewRedisLock(client redis.UniversalClient, key, owner string, ttl time.Duration) (*RedisLock, error) {
	if client == nil || key == "" || owner == "" || ttl <= 0 {
		return nil, errors.New("invalid red packet scheduler lock")
	}
	return &RedisLock{client: client, key: key, owner: owner, ttl: ttl}, nil
}
func (l *RedisLock) Acquire(ctx context.Context) (bool, error) {
	return l.client.SetNX(ctx, l.key, l.owner, l.ttl).Result()
}
func (l *RedisLock) Owned(ctx context.Context) (bool, error) {
	value, err := l.client.Get(ctx, l.key).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	return value == l.owner, err
}
func (l *RedisLock) Renew(ctx context.Context) (bool, error) {
	result, err := renewLockScript.Run(ctx, l.client, []string{l.key}, l.owner, l.ttl.Milliseconds()).Int64()
	return result == 1, err
}
func (l *RedisLock) Release(ctx context.Context) error {
	_, err := releaseLockScript.Run(ctx, l.client, []string{l.key}, l.owner).Result()
	return err
}

type ExpirationConfig struct {
	Interval, LockTTL, ProcessingTimeout time.Duration
	BatchSize                            int
}
type ExpirationRunner struct {
	store   *Store
	state   *RedisState
	lock    *RedisLock
	config  ExpirationConfig
	ready   atomic.Bool
	metrics *relaymetrics.Metrics
}

func NewExpirationRunner(store *Store, state *RedisState, lock *RedisLock, config ExpirationConfig, metric ...*relaymetrics.Metrics) (*ExpirationRunner, error) {
	if store == nil || state == nil || lock == nil || config.Interval <= 0 || config.LockTTL <= config.Interval || config.ProcessingTimeout <= config.LockTTL || config.BatchSize < 1 || config.BatchSize > 500 {
		return nil, errors.New("invalid expiration runner configuration")
	}
	r := &ExpirationRunner{store: store, state: state, lock: lock, config: config}
	if len(metric) > 0 {
		r.metrics = metric[0]
	}
	return r, nil
}
func (r *ExpirationRunner) Ready() bool { return r.ready.Load() }
func (r *ExpirationRunner) Run(ctx context.Context) error {
	r.ready.Store(true)
	defer r.ready.Store(false)
	ticker := time.NewTicker(r.config.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := r.runOnce(ctx); err != nil {
				return err
			}
		}
	}
}
func (r *ExpirationRunner) runOnce(ctx context.Context) error {
	acquired, err := r.lock.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire expiration lock: %w", err)
	}
	if !acquired {
		return nil
	}
	defer r.lock.Release(context.WithoutCancel(ctx))
	if _, err = r.state.Reap(ctx, r.config.BatchSize); err != nil {
		return fmt.Errorf("reap expiration work: %w", err)
	}
	ids, err := r.state.MoveExpired(ctx, r.config.BatchSize, time.Now().UTC().Add(r.config.ProcessingTimeout))
	if err != nil {
		return fmt.Errorf("move expiration work: %w", err)
	}
	for _, raw := range ids {
		owned, lockErr := r.lock.Renew(ctx)
		if lockErr != nil {
			return fmt.Errorf("renew expiration lock: %w", lockErr)
		}
		if !owned {
			return errors.New("expiration lock ownership lost")
		}
		id, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			return fmt.Errorf("invalid expiration work id: %w", parseErr)
		}
		packet, findErr := r.store.FindPacket(ctx, id)
		if findErr != nil {
			return fmt.Errorf("read expiration aggregate: %w", findErr)
		}
		claimCount, claimAmount, claimErr := r.state.ClaimedTotals(ctx, id)
		if claimErr != nil {
			return fmt.Errorf("read unsettled expiration claims: %w", claimErr)
		}
		if claimCount > packet.ReceivedCount || claimAmount > packet.ReceivedAmount {
			// Keep the processing entry until already-accepted Stream claims settle.
			continue
		}
		if _, err = r.store.Expire(ctx, id, time.Now().UTC()); err != nil {
			if r.metrics != nil {
				r.metrics.RedPacketRefund("failed")
			}
			return fmt.Errorf("refund expired red packet: %w", err)
		}
		if r.metrics != nil {
			r.metrics.RedPacketRefund("success")
		}
		if err = r.state.Cleanup(ctx, id); err != nil {
			return fmt.Errorf("cleanup expired red packet: %w", err)
		}
		if err = r.state.CompleteExpiration(ctx, id); err != nil {
			return fmt.Errorf("complete expiration work: %w", err)
		}
	}
	return nil
}
