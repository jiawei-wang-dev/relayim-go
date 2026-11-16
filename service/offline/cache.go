package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	redis "github.com/redis/go-redis/v9"
)

const HotRetention = 7 * 24 * time.Hour

type HotCache interface {
	Put(context.Context, generated.Message) error
	ByID(context.Context, int64, []int64) (map[int64]generated.Message, error)
}

type RedisHotCache struct {
	client    redis.UniversalClient
	namespace string
	ttl       time.Duration
	now       func() time.Time
}

func NewRedisHotCache(client redis.UniversalClient, namespace string, ttl time.Duration) (*RedisHotCache, error) {
	if client == nil || strings.TrimSpace(namespace) == "" || ttl < HotRetention {
		return nil, errors.New("invalid offline hot cache configuration")
	}
	return &RedisHotCache{client: client, namespace: namespace, ttl: ttl, now: time.Now}, nil
}
func (c *RedisHotCache) keys(sessionID int64) (string, string) {
	base := fmt.Sprintf("%s:offline:session:%d", c.namespace, sessionID)
	return base + ":ids", base + ":payload"
}

var putHotScript = redis.NewScript(`
redis.call('ZADD',KEYS[1],ARGV[2],ARGV[1])
redis.call('HSET',KEYS[2],ARGV[1],ARGV[3])
local expired=redis.call('ZRANGEBYSCORE',KEYS[1],'-inf',ARGV[4])
if #expired>0 then redis.call('ZREM',KEYS[1],unpack(expired)); redis.call('HDEL',KEYS[2],unpack(expired)) end
redis.call('EXPIRE',KEYS[1],ARGV[5]); redis.call('EXPIRE',KEYS[2],ARGV[5]); return #expired`)

func (c *RedisHotCache) Put(ctx context.Context, message generated.Message) error {
	if message.MessageId <= 0 || message.SessionId <= 0 || message.CreatedTime.IsZero() {
		return errors.New("invalid hot message")
	}
	value, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode hot message: %w", err)
	}
	ids, payload := c.keys(message.SessionId)
	cutoff := c.now().UTC().Add(-HotRetention).UnixMilli()
	seconds := int64(c.ttl / time.Second)
	if _, err = putHotScript.Run(ctx, c.client, []string{ids, payload}, strconv.FormatInt(message.MessageId, 10), message.CreatedTime.UTC().UnixMilli(), value, cutoff, seconds).Result(); err != nil {
		return fmt.Errorf("write offline hot cache: %w", err)
	}
	return nil
}

func (c *RedisHotCache) ByID(ctx context.Context, sessionID int64, ids []int64) (map[int64]generated.Message, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = strconv.FormatInt(id, 10)
	}
	_, payloadKey := c.keys(sessionID)
	values, err := c.client.HMGet(ctx, payloadKey, keys...).Result()
	if err != nil {
		return nil, err
	}
	rows := make(map[int64]generated.Message, len(ids))
	for i, value := range values {
		raw, ok := value.(string)
		if !ok {
			continue
		}
		var row generated.Message
		if json.Unmarshal([]byte(raw), &row) == nil && row.MessageId == ids[i] && row.SessionId == sessionID {
			rows[row.MessageId] = row
		}
	}
	return rows, nil
}

type CacheFallback struct{}

func (CacheFallback) Put(context.Context, generated.Message) error { return nil }
func (CacheFallback) ByID(context.Context, int64, []int64) (map[int64]generated.Message, error) {
	return nil, errors.New("hot cache unavailable")
}
