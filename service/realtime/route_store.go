package realtime

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	redis "github.com/redis/go-redis/v9"
)

var ErrRouteOwnershipLost = errors.New("realtime route ownership lost")

type RouteLease struct {
	UserID, ExpiresAt               int64
	NodeID, ConnectionID, SessionID string
}

type RouteStore interface {
	Register(context.Context, RouteLease, time.Duration) error
	Owned(context.Context, int64, string) (bool, error)
	Renew(context.Context, int64, string, int64, time.Duration) error
	Delete(context.Context, int64, string) error
}

func (s *RedisRouteStore) Owned(ctx context.Context, userID int64, connectionID string) (bool, error) {
	if userID <= 0 || connectionID == "" {
		return false, errors.New("invalid realtime route ownership query")
	}
	value, err := s.client.HGet(ctx, s.key(userID), "connectionId").Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read realtime route ownership: %w", err)
	}
	return value == connectionID, nil
}

type RedisRouteStore struct {
	client redis.UniversalClient
	prefix string
}

var registerRouteScript = redis.NewScript(`
redis.call('HSET', KEYS[1], 'nodeId', ARGV[1], 'connectionId', ARGV[2], 'sessionId', ARGV[3], 'expiresAt', ARGV[4])
redis.call('PEXPIRE', KEYS[1], ARGV[5])
return 1`)
var renewRouteScript = redis.NewScript(`
if redis.call('HGET', KEYS[1], 'connectionId') ~= ARGV[1] then return 0 end
redis.call('HSET', KEYS[1], 'expiresAt', ARGV[2])
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return 1`)
var deleteRouteScript = redis.NewScript(`
if redis.call('HGET', KEYS[1], 'connectionId') ~= ARGV[1] then return 0 end
return redis.call('DEL', KEYS[1])`)

func NewRedisRouteStore(client redis.UniversalClient, namespace string) (*RedisRouteStore, error) {
	if client == nil || strings.TrimSpace(namespace) == "" {
		return nil, errors.New("realtime route store dependencies are required")
	}
	return &RedisRouteStore{client: client, prefix: strings.Trim(namespace, ":") + ":ws:user:"}, nil
}

func (s *RedisRouteStore) key(userID int64) string { return s.prefix + strconv.FormatInt(userID, 10) }

func (s *RedisRouteStore) Register(ctx context.Context, lease RouteLease, ttl time.Duration) error {
	if lease.UserID <= 0 || lease.NodeID == "" || lease.ConnectionID == "" || lease.SessionID == "" || ttl <= 0 {
		return errors.New("invalid realtime route lease")
	}
	_, err := registerRouteScript.Run(ctx, s.client, []string{s.key(lease.UserID)}, lease.NodeID, lease.ConnectionID, lease.SessionID, lease.ExpiresAt, ttl.Milliseconds()).Result()
	if err != nil {
		return fmt.Errorf("register realtime route: %w", err)
	}
	return nil
}

func (s *RedisRouteStore) Renew(ctx context.Context, userID int64, connectionID string, expiresAt int64, ttl time.Duration) error {
	result, err := renewRouteScript.Run(ctx, s.client, []string{s.key(userID)}, connectionID, expiresAt, ttl.Milliseconds()).Int()
	if err != nil {
		return fmt.Errorf("renew realtime route: %w", err)
	}
	if result != 1 {
		return ErrRouteOwnershipLost
	}
	return nil
}

func (s *RedisRouteStore) Delete(ctx context.Context, userID int64, connectionID string) error {
	_, err := deleteRouteScript.Run(ctx, s.client, []string{s.key(userID)}, connectionID).Result()
	if err != nil {
		return fmt.Errorf("delete realtime route: %w", err)
	}
	return nil
}
