package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
	redis "github.com/redis/go-redis/v9"
)

const HotRetention = 7 * 24 * time.Hour

type HotCache interface {
	Put(context.Context, generated.Message) error
	Before(context.Context, int64, time.Time, int64, int) ([]generated.Message, error)
	RemoveThrough(context.Context, int64, int64) error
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

func (c *RedisHotCache) Before(ctx context.Context, sessionID int64, before time.Time, beforeID int64, limit int) ([]generated.Message, error) {
	if sessionID <= 0 || before.IsZero() || beforeID <= 0 || limit < 1 || limit > 200 {
		return nil, ErrInvalidCursor
	}
	idsKey, payloadKey := c.keys(sessionID)
	members, err := c.client.ZRevRangeByScoreWithScores(ctx, idsKey, &redis.ZRangeBy{Max: strconv.FormatInt(before.UTC().UnixMilli(), 10), Min: strconv.FormatInt(c.now().UTC().Add(-HotRetention).UnixMilli(), 10), Offset: 0, Count: int64(limit * 2)}).Result()
	if err != nil {
		return nil, fmt.Errorf("read offline hot index: %w", err)
	}
	ids := make([]string, 0, len(members))
	for _, member := range members {
		id := fmt.Sprint(member.Member)
		if member.Score == float64(before.UTC().UnixMilli()) {
			parsed, _ := strconv.ParseInt(id, 10, 64)
			if parsed >= beforeID {
				continue
			}
		}
		ids = append(ids, id)
		if len(ids) == limit {
			break
		}
	}
	if len(ids) == 0 {
		return []generated.Message{}, nil
	}
	values, err := c.client.HMGet(ctx, payloadKey, ids...).Result()
	if err != nil {
		return nil, fmt.Errorf("read offline hot payload: %w", err)
	}
	rows := make([]generated.Message, 0, len(values))
	for _, raw := range values {
		if raw == nil {
			continue
		}
		var row generated.Message
		if err = json.Unmarshal([]byte(fmt.Sprint(raw)), &row); err != nil {
			return nil, fmt.Errorf("decode offline hot payload: %w", err)
		}
		rows = append(rows, row)
	}
	sortMessages(rows)
	return rows, nil
}

func (c *RedisHotCache) RemoveThrough(ctx context.Context, sessionID, messageID int64) error {
	if sessionID <= 0 || messageID <= 0 {
		return ErrInvalidCursor
	}
	idsKey, payloadKey := c.keys(sessionID)
	members, err := c.client.ZRange(ctx, idsKey, 0, -1).Result()
	if err != nil {
		return err
	}
	remove := make([]any, 0)
	fields := make([]string, 0)
	for _, member := range members {
		id, e := strconv.ParseInt(member, 10, 64)
		if e == nil && id <= messageID {
			remove = append(remove, member)
			fields = append(fields, member)
		}
	}
	if len(remove) == 0 {
		return nil
	}
	pipe := c.client.TxPipeline()
	pipe.ZRem(ctx, idsKey, remove...)
	pipe.HDel(ctx, payloadKey, fields...)
	_, err = pipe.Exec(ctx)
	return err
}

func sortMessages(rows []generated.Message) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CreatedTime.Equal(rows[j].CreatedTime) {
			return rows[i].MessageId > rows[j].MessageId
		}
		return rows[i].CreatedTime.After(rows[j].CreatedTime)
	})
}

type CacheFallback struct{}

func (CacheFallback) Put(context.Context, generated.Message) error { return nil }
func (CacheFallback) Before(context.Context, int64, time.Time, int64, int) ([]generated.Message, error) {
	return nil, errors.New("hot cache unavailable")
}
func (CacheFallback) RemoveThrough(context.Context, int64, int64) error { return nil }
