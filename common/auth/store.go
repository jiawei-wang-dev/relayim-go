package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	redis "github.com/redis/go-redis/v9"
)

var (
	ErrSessionNotFound = errors.New("authentication session not found")
	ErrRefreshReplayed = errors.New("refresh token is no longer active")
)

type Session struct {
	UserID      int64
	SessionID   string
	AccessJTI   string
	RefreshHash string
}

func (s Session) Validate() error {
	if s.UserID <= 0 || s.SessionID == "" || s.AccessJTI == "" || len(s.RefreshHash) != 64 {
		return errors.New("authentication session is invalid")
	}
	if strings.ContainsAny(s.SessionID+s.AccessJTI+s.RefreshHash, "|\r\n") {
		return errors.New("authentication session contains an invalid delimiter")
	}
	return nil
}

func (s Session) record() string {
	return strconv.FormatInt(s.UserID, 10) + "|" + s.SessionID + "|" + s.AccessJTI + "|" + s.RefreshHash
}

func parseSession(value string) (Session, error) {
	parts := strings.Split(value, "|")
	if len(parts) != 4 {
		return Session{}, ErrSessionNotFound
	}
	userID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return Session{}, ErrSessionNotFound
	}
	session := Session{UserID: userID, SessionID: parts[1], AccessJTI: parts[2], RefreshHash: parts[3]}
	if err := session.Validate(); err != nil {
		return Session{}, ErrSessionNotFound
	}
	return session, nil
}

type SessionStore interface {
	Create(context.Context, Session, time.Duration, time.Duration, bool) error
	Rotate(context.Context, string, Session, time.Duration, time.Duration) error
	FindAccess(context.Context, string) (Session, error)
	FindRefresh(context.Context, string) (Session, error)
	Revoke(context.Context, int64, string) error
	RevokeUser(context.Context, int64) error
	Ping(context.Context) error
	Close() error
}

type KeyBuilder struct{ namespace string }

func NewKeyBuilder(namespace string) (KeyBuilder, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" || strings.ContainsAny(namespace, " :\r\n") {
		return KeyBuilder{}, errors.New("Redis key namespace is invalid")
	}
	return KeyBuilder{namespace: namespace}, nil
}

func (b KeyBuilder) Access(jti string) string   { return b.namespace + ":access_token:" + jti }
func (b KeyBuilder) Refresh(hash string) string { return b.namespace + ":refresh_token:" + hash }
func (b KeyBuilder) UserAccess(id int64) string {
	return b.namespace + ":user:access:" + strconv.FormatInt(id, 10)
}
func (b KeyBuilder) UserRefresh(id int64) string {
	return b.namespace + ":user:refresh:" + strconv.FormatInt(id, 10)
}

type RedisStore struct {
	client redis.UniversalClient
	keys   KeyBuilder
}

func NewRedisStore(client redis.UniversalClient, keys KeyBuilder) (*RedisStore, error) {
	if client == nil || keys.namespace == "" {
		return nil, errors.New("initialize Redis session store: client and key builder are required")
	}
	return &RedisStore{client: client, keys: keys}, nil
}

const createSessionLua = `
if ARGV[4] == '1' then
  for _, value in ipairs(redis.call('HVALS', KEYS[3])) do redis.call('DEL', ARGV[5] .. value) end
  for _, value in ipairs(redis.call('HVALS', KEYS[4])) do redis.call('DEL', ARGV[6] .. value) end
  redis.call('DEL', KEYS[3], KEYS[4])
end
redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2])
redis.call('SET', KEYS[2], ARGV[1], 'PX', ARGV[3])
redis.call('HSET', KEYS[3], ARGV[7], ARGV[8])
redis.call('HSET', KEYS[4], ARGV[7], ARGV[9])
redis.call('PEXPIRE', KEYS[3], ARGV[2])
redis.call('PEXPIRE', KEYS[4], ARGV[3])
return 1`

func (s *RedisStore) Create(ctx context.Context, session Session, accessTTL, refreshTTL time.Duration, singleLogin bool) error {
	if err := validateTTLs(session, accessTTL, refreshTTL); err != nil {
		return err
	}
	flag := "0"
	if singleLogin {
		flag = "1"
	}
	keys := []string{s.keys.Access(session.AccessJTI), s.keys.Refresh(session.RefreshHash), s.keys.UserAccess(session.UserID), s.keys.UserRefresh(session.UserID)}
	_, err := s.client.Eval(ctx, createSessionLua, keys, session.record(), accessTTL.Milliseconds(), refreshTTL.Milliseconds(), flag,
		s.keys.Access(""), s.keys.Refresh(""), session.SessionID, session.AccessJTI, session.RefreshHash).Result()
	if err != nil {
		return fmt.Errorf("create Redis authentication session: %w", err)
	}
	return nil
}

const rotateSessionLua = `
local current = redis.call('GET', KEYS[1])
if not current or current ~= ARGV[1] then return 0 end
if redis.call('HGET', KEYS[2], ARGV[10]) ~= ARGV[2] then return 0 end
redis.call('DEL', KEYS[1], ARGV[3] .. ARGV[4])
redis.call('SET', KEYS[3], ARGV[5], 'PX', ARGV[6])
redis.call('SET', KEYS[4], ARGV[5], 'PX', ARGV[7])
redis.call('HSET', KEYS[5], ARGV[10], ARGV[8])
redis.call('HSET', KEYS[2], ARGV[10], ARGV[9])
redis.call('PEXPIRE', KEYS[5], ARGV[6])
redis.call('PEXPIRE', KEYS[2], ARGV[7])
return 1`

func (s *RedisStore) Rotate(ctx context.Context, oldRefreshHash string, next Session, accessTTL, refreshTTL time.Duration) error {
	if err := validateTTLs(next, accessTTL, refreshTTL); err != nil {
		return err
	}
	old, err := s.FindRefresh(ctx, oldRefreshHash)
	if err != nil {
		return ErrRefreshReplayed
	}
	if old.UserID != next.UserID || old.SessionID != next.SessionID {
		return ErrRefreshReplayed
	}
	keys := []string{s.keys.Refresh(oldRefreshHash), s.keys.UserRefresh(old.UserID), s.keys.Access(next.AccessJTI), s.keys.Refresh(next.RefreshHash), s.keys.UserAccess(next.UserID)}
	result, err := s.client.Eval(ctx, rotateSessionLua, keys, old.record(), oldRefreshHash, s.keys.Access(""), old.AccessJTI,
		next.record(), accessTTL.Milliseconds(), refreshTTL.Milliseconds(), next.AccessJTI, next.RefreshHash, next.SessionID).Int()
	if err != nil {
		return fmt.Errorf("rotate Redis authentication session: %w", err)
	}
	if result != 1 {
		return ErrRefreshReplayed
	}
	return nil
}

func (s *RedisStore) FindAccess(ctx context.Context, jti string) (Session, error) {
	return s.find(ctx, s.keys.Access(jti))
}

func (s *RedisStore) FindRefresh(ctx context.Context, hash string) (Session, error) {
	return s.find(ctx, s.keys.Refresh(hash))
}

func (s *RedisStore) find(ctx context.Context, key string) (Session, error) {
	value, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("read Redis authentication session: %w", err)
	}
	return parseSession(value)
}

const revokeSessionLua = `
local access = redis.call('HGET', KEYS[1], ARGV[3])
local refresh = redis.call('HGET', KEYS[2], ARGV[3])
if access then
  redis.call('DEL', ARGV[1] .. access)
  if refresh then redis.call('DEL', ARGV[2] .. refresh) end
  redis.call('HDEL', KEYS[1], ARGV[3])
  redis.call('HDEL', KEYS[2], ARGV[3])
elseif refresh then
  redis.call('DEL', ARGV[2] .. refresh)
  redis.call('HDEL', KEYS[2], ARGV[3])
end
return 1`

func (s *RedisStore) Revoke(ctx context.Context, userID int64, sessionID string) error {
	if userID <= 0 || sessionID == "" {
		return errors.New("revoke identity is invalid")
	}
	_, err := s.client.Eval(ctx, revokeSessionLua,
		[]string{s.keys.UserAccess(userID), s.keys.UserRefresh(userID)}, s.keys.Access(""), s.keys.Refresh(""), sessionID).Result()
	if err != nil {
		return fmt.Errorf("revoke Redis authentication session: %w", err)
	}
	return nil
}

const revokeUserLua = `
for _, access in ipairs(redis.call('HVALS', KEYS[1])) do redis.call('DEL', ARGV[1] .. access) end
for _, refresh in ipairs(redis.call('HVALS', KEYS[2])) do redis.call('DEL', ARGV[2] .. refresh) end
redis.call('DEL', KEYS[1], KEYS[2])
return 1`

func (s *RedisStore) RevokeUser(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return errors.New("revoke user id is invalid")
	}
	_, err := s.client.Eval(ctx, revokeUserLua, []string{s.keys.UserAccess(userID), s.keys.UserRefresh(userID)}, s.keys.Access(""), s.keys.Refresh("")).Result()
	if err != nil {
		return fmt.Errorf("revoke Redis user sessions: %w", err)
	}
	return nil
}

func (s *RedisStore) Ping(ctx context.Context) error { return s.client.Ping(ctx).Err() }
func (s *RedisStore) Close() error                   { return s.client.Close() }

func validateTTLs(session Session, accessTTL, refreshTTL time.Duration) error {
	if err := session.Validate(); err != nil {
		return err
	}
	if accessTTL <= 0 || refreshTTL <= accessTTL {
		return errors.New("authentication session TTLs are invalid")
	}
	return nil
}

type memoryEntry struct {
	session Session
	expires time.Time
}

type MemoryStore struct {
	mu      sync.Mutex
	now     func() time.Time
	access  map[string]memoryEntry
	refresh map[string]memoryEntry
	userA   map[int64]map[string]string
	userR   map[int64]map[string]string
	closed  bool
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{now: time.Now, access: map[string]memoryEntry{}, refresh: map[string]memoryEntry{}, userA: map[int64]map[string]string{}, userR: map[int64]map[string]string{}}
}

func (s *MemoryStore) Create(_ context.Context, session Session, accessTTL, refreshTTL time.Duration, single bool) error {
	if err := validateTTLs(session, accessTTL, refreshTTL); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("session store is closed")
	}
	if single {
		s.revokeUserLocked(session.UserID)
	}
	now := s.now()
	s.access[session.AccessJTI] = memoryEntry{session, now.Add(accessTTL)}
	s.refresh[session.RefreshHash] = memoryEntry{session, now.Add(refreshTTL)}
	if s.userA[session.UserID] == nil {
		s.userA[session.UserID] = map[string]string{}
		s.userR[session.UserID] = map[string]string{}
	}
	s.userA[session.UserID][session.SessionID], s.userR[session.UserID][session.SessionID] = session.AccessJTI, session.RefreshHash
	return nil
}

func (s *MemoryStore) Rotate(_ context.Context, oldHash string, next Session, accessTTL, refreshTTL time.Duration) error {
	if err := validateTTLs(next, accessTTL, refreshTTL); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.refresh[oldHash]
	if !ok || !old.expires.After(s.now()) || old.session.UserID != next.UserID || old.session.SessionID != next.SessionID || s.userR[next.UserID][next.SessionID] != oldHash {
		return ErrRefreshReplayed
	}
	delete(s.access, old.session.AccessJTI)
	delete(s.refresh, oldHash)
	now := s.now()
	s.access[next.AccessJTI] = memoryEntry{next, now.Add(accessTTL)}
	s.refresh[next.RefreshHash] = memoryEntry{next, now.Add(refreshTTL)}
	s.userA[next.UserID][next.SessionID], s.userR[next.UserID][next.SessionID] = next.AccessJTI, next.RefreshHash
	return nil
}

func (s *MemoryStore) FindAccess(_ context.Context, key string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findLocked(s.access, key)
}
func (s *MemoryStore) FindRefresh(_ context.Context, key string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findLocked(s.refresh, key)
}
func (s *MemoryStore) findLocked(values map[string]memoryEntry, key string) (Session, error) {
	entry, ok := values[key]
	if !ok || !entry.expires.After(s.now()) {
		delete(values, key)
		return Session{}, ErrSessionNotFound
	}
	return entry.session, nil
}
func (s *MemoryStore) Revoke(_ context.Context, userID int64, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key := s.userA[userID][sessionID]; key != "" {
		delete(s.access, key)
		delete(s.userA[userID], sessionID)
	}
	if key := s.userR[userID][sessionID]; key != "" {
		delete(s.refresh, key)
		delete(s.userR[userID], sessionID)
	}
	return nil
}
func (s *MemoryStore) RevokeUser(_ context.Context, userID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokeUserLocked(userID)
	return nil
}
func (s *MemoryStore) revokeUserLocked(userID int64) {
	for _, key := range s.userA[userID] {
		delete(s.access, key)
	}
	for _, key := range s.userR[userID] {
		delete(s.refresh, key)
	}
	delete(s.userA, userID)
	delete(s.userR, userID)
}
func (s *MemoryStore) Ping(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("session store is closed")
	}
	return nil
}
func (s *MemoryStore) Close() error { s.mu.Lock(); defer s.mu.Unlock(); s.closed = true; return nil }
