package redpacket

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	redis "github.com/redis/go-redis/v9"
)

const (
	ClaimSuccess   = "OK"
	ClaimDuplicate = "DUPLICATE"
	ClaimEmpty     = "EMPTY"
	ClaimExpired   = "EXPIRED"
	ClaimMissing   = "MISSING"
)

type KeyBuilder struct{ namespace string }

func NewKeyBuilder(namespace string) (KeyBuilder, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return KeyBuilder{}, errors.New("red packet Redis namespace is required")
	}
	return KeyBuilder{namespace: namespace}, nil
}
func (k KeyBuilder) Pool(id int64) string {
	return fmt.Sprintf("%s:redpacket:%d:pool", k.namespace, id)
}
func (k KeyBuilder) Records(id int64) string {
	return fmt.Sprintf("%s:redpacket:%d:records", k.namespace, id)
}
func (k KeyBuilder) Meta(id int64) string {
	return fmt.Sprintf("%s:redpacket:%d:meta", k.namespace, id)
}
func (k KeyBuilder) Expire() string        { return k.namespace + ":redpacket:expire" }
func (k KeyBuilder) Processing() string    { return k.namespace + ":redpacket:expire:processing" }
func (k KeyBuilder) ReceiveStream() string { return k.namespace + ":redpacket:receive:stream" }
func (k KeyBuilder) ReceiveDLQ() string    { return k.namespace + ":redpacket:receive:dlq" }
func (k KeyBuilder) Lock() string          { return k.namespace + ":redpacket:expire:lock" }

type RedisState struct {
	client              redis.UniversalClient
	keys                KeyBuilder
	ttl, claimRetention time.Duration
	now                 func() time.Time
}

func NewRedisState(client redis.UniversalClient, keys KeyBuilder, ttl, claimRetention time.Duration) (*RedisState, error) {
	if client == nil || ttl <= claimRetention || claimRetention <= 0 {
		return nil, errors.New("invalid red packet Redis configuration")
	}
	return &RedisState{client: client, keys: keys, ttl: ttl, claimRetention: claimRetention, now: time.Now}, nil
}

var initializeScript = redis.NewScript(`
if redis.call('HGET',KEYS[3],'initialized') == '1' then return 0 end
if #ARGV < 5 then return redis.error_reply('amounts required') end
if tonumber(ARGV[2])<=tonumber(ARGV[4]) then
  redis.call('HSET',KEYS[3],'initialized','1','status','expired','expiresAt',ARGV[2])
  redis.call('EXPIRE',KEYS[3],ARGV[3])
  redis.call('ZADD',KEYS[4],ARGV[2],ARGV[1])
  return 1
end
for i=5,#ARGV do redis.call('RPUSH',KEYS[1],ARGV[i]) end
redis.call('HSET',KEYS[3],'initialized','1','status','active','expiresAt',ARGV[2])
redis.call('EXPIRE',KEYS[1],ARGV[3]);redis.call('EXPIRE',KEYS[2],ARGV[3]);redis.call('EXPIRE',KEYS[3],ARGV[3])
redis.call('ZADD',KEYS[4],ARGV[2],ARGV[1]);return 1`)

func (s *RedisState) Initialize(ctx context.Context, id int64, expires time.Time, amounts []int64) error {
	if id <= 0 || len(amounts) == 0 || expires.IsZero() {
		return ErrInvalidRequest
	}
	// Late Outbox replay must still publish the accepted historical message
	// and schedule durable refund processing, but never resurrect claimable money.
	args := []any{strconv.FormatInt(id, 10), expires.UTC().UnixMilli(), int64(s.ttl / time.Second), s.now().UTC().UnixMilli()}
	for _, amount := range amounts {
		if amount <= 0 {
			return ErrInvalidAmount
		}
		args = append(args, amount)
	}
	_, err := initializeScript.Run(ctx, s.client, []string{s.keys.Pool(id), s.keys.Records(id), s.keys.Meta(id), s.keys.Expire()}, args...).Result()
	if err != nil {
		return fmt.Errorf("initialize red packet Redis state: %w", err)
	}
	return nil
}

var claimScript = redis.NewScript(`
local status=redis.call('HGET',KEYS[3],'status');if not status then return {'MISSING','0','0'} end
local existing=redis.call('HGET',KEYS[2],ARGV[1]);if existing then return {'DUPLICATE',existing,'0'} end
if status=='depleted' then return {'EMPTY','0','0'} end
if status~='active' or tonumber(redis.call('HGET',KEYS[3],'expiresAt'))<=tonumber(ARGV[3]) then return {'EXPIRED','0','0'} end
local amount=redis.call('LPOP',KEYS[1]);if not amount then return {'EMPTY','0','0'} end
redis.call('HSET',KEYS[2],ARGV[1],amount)
if redis.call('PTTL',KEYS[2]) < 0 then redis.call('PEXPIRE',KEYS[2],ARGV[5]) end
local completed=0;if redis.call('LLEN',KEYS[1])==0 then completed=1;redis.call('HSET',KEYS[3],'status','depleted') end
redis.call('XADD',KEYS[4],'*','claimId',ARGV[2],'redPacketId',ARGV[4],'receiverId',ARGV[1],'amount',amount,'receivedAt',ARGV[3])
return {'OK',amount,tostring(completed)}`)

type ClaimResult struct {
	Code      string
	Amount    int64
	Completed bool
}

func (s *RedisState) Claim(ctx context.Context, id, userID int64, claimID string) (ClaimResult, error) {
	if id <= 0 || userID <= 0 || claimID == "" {
		return ClaimResult{}, ErrInvalidRequest
	}
	now := s.now().UTC()
	result, err := claimScript.Run(ctx, s.client, []string{s.keys.Pool(id), s.keys.Records(id), s.keys.Meta(id), s.keys.ReceiveStream()}, userID, claimID, now.UnixMilli(), id, s.claimRetention.Milliseconds()).Slice()
	if err != nil {
		return ClaimResult{}, fmt.Errorf("claim red packet: %w", err)
	}
	if len(result) != 3 {
		return ClaimResult{}, errors.New("invalid red packet claim response")
	}
	code := fmt.Sprint(result[0])
	amount, parseErr := strconv.ParseInt(fmt.Sprint(result[1]), 10, 64)
	if parseErr != nil || amount < 0 {
		return ClaimResult{}, errors.New("invalid red packet claim amount response")
	}
	return ClaimResult{Code: code, Amount: amount, Completed: fmt.Sprint(result[2]) == "1"}, nil
}
func (s *RedisState) Received(ctx context.Context, id, userID int64) (int64, error) {
	value, err := s.client.HGet(ctx, s.keys.Records(id), strconv.FormatInt(userID, 10)).Int64()
	return value, err
}
func (s *RedisState) ClaimedTotals(ctx context.Context, id int64) (int, int64, error) {
	values, err := s.client.HVals(ctx, s.keys.Records(id)).Result()
	if err != nil {
		return 0, 0, err
	}
	var total int64
	for _, value := range values {
		amount, parseErr := strconv.ParseInt(value, 10, 64)
		if parseErr != nil || amount <= 0 || total > int64(^uint64(0)>>1)-amount {
			return 0, 0, errors.New("invalid red packet claimed amount")
		}
		total += amount
	}
	return len(values), total, nil
}
func (s *RedisState) Cleanup(ctx context.Context, id int64) error {
	pipe := s.client.TxPipeline()
	pipe.Del(ctx, s.keys.Pool(id), s.keys.Records(id), s.keys.Meta(id))
	pipe.ZRem(ctx, s.keys.Expire(), id)
	_, err := pipe.Exec(ctx)
	return err
}

var moveExpiredScript = redis.NewScript(`local ids=redis.call('ZRANGEBYSCORE',KEYS[1],'-inf',ARGV[1],'LIMIT',0,ARGV[2]);for _,id in ipairs(ids) do if redis.call('ZREM',KEYS[1],id)==1 then redis.call('ZADD',KEYS[2],ARGV[3],id) end end;return ids`)

func (s *RedisState) MoveExpired(ctx context.Context, limit int, processingUntil time.Time) ([]string, error) {
	if limit < 1 || limit > 500 {
		return nil, ErrInvalidRequest
	}
	values, err := moveExpiredScript.Run(ctx, s.client, []string{s.keys.Expire(), s.keys.Processing()}, s.now().UTC().UnixMilli(), limit, processingUntil.UTC().UnixMilli()).StringSlice()
	return values, err
}
func (s *RedisState) CompleteExpiration(ctx context.Context, id int64) error {
	return s.client.ZRem(ctx, s.keys.Processing(), id).Err()
}

var reapScript = redis.NewScript(`local ids=redis.call('ZRANGEBYSCORE',KEYS[1],'-inf',ARGV[1],'LIMIT',0,ARGV[2]);for _,id in ipairs(ids) do if redis.call('ZREM',KEYS[1],id)==1 then redis.call('ZADD',KEYS[2],ARGV[1],id) end end;return #ids`)

func (s *RedisState) Reap(ctx context.Context, limit int) (int64, error) {
	return reapScript.Run(ctx, s.client, []string{s.keys.Processing(), s.keys.Expire()}, s.now().UTC().UnixMilli(), limit).Int64()
}
