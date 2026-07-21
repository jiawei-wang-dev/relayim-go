package verification

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	redis "github.com/redis/go-redis/v9"
)

var (
	ErrInvalidCode = errors.New("verification code is invalid or expired")
	ErrTooFrequent = errors.New("verification code was requested too recently")
)

type Purpose string

const (
	PurposeRegister Purpose = "register"
	PurposeLogin    Purpose = "login"
	PurposeReset    Purpose = "reset"
)

func (p Purpose) Validate() error {
	switch p {
	case PurposeRegister, PurposeLogin, PurposeReset:
		return nil
	default:
		return errors.New("verification purpose is invalid")
	}
}

type Config struct {
	TTL          time.Duration
	SendInterval time.Duration
	MaxAttempts  int
	HashPepper   string
}

func (c Config) Validate() error {
	if c.TTL < time.Minute || c.TTL > 30*time.Minute {
		return errors.New("verification TTL must be between one and thirty minutes")
	}
	if c.SendInterval < 10*time.Second || c.SendInterval > c.TTL {
		return errors.New("verification send interval is invalid")
	}
	if c.MaxAttempts < 1 || c.MaxAttempts > 10 {
		return errors.New("verification maximum attempts must be between 1 and 10")
	}
	if len(c.HashPepper) < 32 {
		return errors.New("verification hash pepper must contain at least 32 bytes")
	}
	return nil
}

type Sender interface {
	Send(context.Context, string, Purpose, string, string) error
}
type Store interface {
	Save(context.Context, string, Purpose, string, time.Duration, time.Duration) error
	Consume(context.Context, string, Purpose, string, int) error
	Ping(context.Context) error
}

type Service struct {
	config Config
	store  Store
	sender Sender
}

func NewService(config Config, store Store, sender Sender) (*Service, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if store == nil || sender == nil {
		return nil, errors.New("verification store and sender are required")
	}
	return &Service{config: config, store: store, sender: sender}, nil
}

func (s *Service) Send(ctx context.Context, account string, purpose Purpose) (string, error) {
	account = normalizeAccount(account)
	if account == "" {
		return "", errors.New("verification account is required")
	}
	if err := purpose.Validate(); err != nil {
		return "", err
	}
	code, err := generateCode()
	if err != nil {
		return "", fmt.Errorf("generate verification code: %w", err)
	}
	digest := s.digest(account, purpose, code)
	if err := s.store.Save(ctx, account, purpose, digest, s.config.TTL, s.config.SendInterval); err != nil {
		return "", err
	}
	eventID, err := randomEventID()
	if err != nil {
		return "", err
	}
	if err := s.sender.Send(ctx, account, purpose, code, eventID); err != nil {
		return "", fmt.Errorf("send verification code: %w", err)
	}
	return eventID, nil
}

func (s *Service) Verify(ctx context.Context, account string, purpose Purpose, code string) error {
	account = normalizeAccount(account)
	if account == "" || code == "" {
		return ErrInvalidCode
	}
	if err := purpose.Validate(); err != nil {
		return ErrInvalidCode
	}
	return s.store.Consume(ctx, account, purpose, s.digest(account, purpose, code), s.config.MaxAttempts)
}

func (s *Service) digest(account string, purpose Purpose, code string) string {
	mac := hmac.New(sha256.New, []byte(s.config.HashPepper))
	_, _ = fmt.Fprintf(mac, "%s\n%s\n%s", purpose, account, code)
	return hex.EncodeToString(mac.Sum(nil))
}
func normalizeAccount(account string) string { return strings.ToLower(strings.TrimSpace(account)) }
func generateCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}
func randomEventID() (string, error) {
	value := make([]byte, 12)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

type RedisKeyBuilder struct{ namespace string }

func NewRedisKeyBuilder(namespace string) (RedisKeyBuilder, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" || strings.ContainsAny(namespace, " :\r\n") {
		return RedisKeyBuilder{}, errors.New("verification Redis namespace is invalid")
	}
	return RedisKeyBuilder{namespace}, nil
}
func (b RedisKeyBuilder) account(account string) string {
	digest := sha256.Sum256([]byte(normalizeAccount(account)))
	return hex.EncodeToString(digest[:])
}
func (b RedisKeyBuilder) Code(account string, purpose Purpose) string {
	return b.namespace + ":verification:code:" + string(purpose) + ":" + b.account(account)
}
func (b RedisKeyBuilder) Attempts(account string, purpose Purpose) string {
	return b.namespace + ":verification:attempts:" + string(purpose) + ":" + b.account(account)
}
func (b RedisKeyBuilder) Rate(account string, purpose Purpose) string {
	return b.namespace + ":verification:rate:" + string(purpose) + ":" + b.account(account)
}

type RedisStore struct {
	client redis.UniversalClient
	keys   RedisKeyBuilder
}

func NewRedisStore(client redis.UniversalClient, keys RedisKeyBuilder) (*RedisStore, error) {
	if client == nil || keys.namespace == "" {
		return nil, errors.New("verification Redis store dependencies are required")
	}
	return &RedisStore{client, keys}, nil
}

const saveLua = `
if redis.call('EXISTS', KEYS[3]) == 1 then return 0 end
redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2])
redis.call('DEL', KEYS[2])
redis.call('SET', KEYS[3], '1', 'PX', ARGV[3])
return 1`

func (s *RedisStore) Save(ctx context.Context, account string, purpose Purpose, digest string, ttl, interval time.Duration) error {
	result, err := s.client.Eval(ctx, saveLua, []string{s.keys.Code(account, purpose), s.keys.Attempts(account, purpose), s.keys.Rate(account, purpose)}, digest, ttl.Milliseconds(), interval.Milliseconds()).Int()
	if err != nil {
		return fmt.Errorf("save verification code: %w", err)
	}
	if result != 1 {
		return ErrTooFrequent
	}
	return nil
}

const consumeLua = `
local expected = redis.call('GET', KEYS[1])
if not expected then return 0 end
if expected == ARGV[1] then redis.call('DEL', KEYS[1], KEYS[2]); return 1 end
local attempts = redis.call('INCR', KEYS[2])
local ttl = redis.call('PTTL', KEYS[1])
if ttl > 0 then redis.call('PEXPIRE', KEYS[2], ttl) end
if attempts >= tonumber(ARGV[2]) then redis.call('DEL', KEYS[1], KEYS[2]) end
return 0`

func (s *RedisStore) Consume(ctx context.Context, account string, purpose Purpose, digest string, max int) error {
	result, err := s.client.Eval(ctx, consumeLua, []string{s.keys.Code(account, purpose), s.keys.Attempts(account, purpose)}, digest, max).Int()
	if err != nil {
		return fmt.Errorf("consume verification code: %w", err)
	}
	if result != 1 {
		return ErrInvalidCode
	}
	return nil
}
func (s *RedisStore) Ping(ctx context.Context) error { return s.client.Ping(ctx).Err() }

type memoryCode struct {
	digest   string
	expires  time.Time
	attempts int
	nextSend time.Time
}
type MemoryStore struct {
	mu     sync.Mutex
	now    func() time.Time
	values map[string]memoryCode
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{now: time.Now, values: map[string]memoryCode{}}
}
func memoryKey(account string, purpose Purpose) string {
	return string(purpose) + "|" + normalizeAccount(account)
}
func (s *MemoryStore) Save(_ context.Context, account string, purpose Purpose, digest string, ttl, interval time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := memoryKey(account, purpose)
	old := s.values[key]
	now := s.now()
	if old.nextSend.After(now) {
		return ErrTooFrequent
	}
	s.values[key] = memoryCode{digest: digest, expires: now.Add(ttl), nextSend: now.Add(interval)}
	return nil
}
func (s *MemoryStore) Consume(_ context.Context, account string, purpose Purpose, digest string, max int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := memoryKey(account, purpose)
	item, ok := s.values[key]
	if !ok || !item.expires.After(s.now()) {
		delete(s.values, key)
		return ErrInvalidCode
	}
	if hmac.Equal([]byte(item.digest), []byte(digest)) {
		delete(s.values, key)
		return nil
	}
	item.attempts++
	if item.attempts >= max {
		delete(s.values, key)
	} else {
		s.values[key] = item
	}
	return ErrInvalidCode
}
func (s *MemoryStore) Ping(context.Context) error { return nil }

type CaptureSender struct {
	mu         sync.Mutex
	deliveries map[string]string
}

func NewCaptureSender() *CaptureSender { return &CaptureSender{deliveries: map[string]string{}} }
func (s *CaptureSender) Send(_ context.Context, account string, purpose Purpose, code, eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deliveries[memoryKey(account, purpose)] = code + "|" + eventID
	return nil
}
func (s *CaptureSender) Code(account string, purpose Purpose) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	value := s.deliveries[memoryKey(account, purpose)]
	return strings.Split(value, "|")[0]
}
