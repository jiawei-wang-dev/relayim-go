package realtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	redis "github.com/redis/go-redis/v9"
)

var (
	ErrPublishInProgress = errors.New("message publish for clientMessageId is in progress")
	ErrClientIDConflict  = errors.New("clientMessageId was already used for different message content")
)

type CanonicalPusher interface {
	KPushBytes(context.Context, string, string, []byte) error
}

type KafkaMessagePublisher struct {
	redis       redis.UniversalClient
	pusher      CanonicalPusher
	ids         MessageIDGenerator
	namespace   string
	timeout     time.Duration
	dedupeTTL   time.Duration
	lockTTL     time.Duration
	now         func() time.Time
	ownerPrefix string
}

var unlockPublishScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
return redis.call('DEL', KEYS[1])`)

func NewKafkaMessagePublisher(client redis.UniversalClient, pusher CanonicalPusher, ids MessageIDGenerator, namespace, ownerPrefix string, timeout, dedupeTTL, lockTTL time.Duration) (*KafkaMessagePublisher, error) {
	if client == nil || pusher == nil || ids == nil || namespace == "" || ownerPrefix == "" || timeout <= 0 || dedupeTTL <= lockTTL || lockTTL <= timeout {
		return nil, errors.New("invalid canonical message publisher dependencies")
	}
	return &KafkaMessagePublisher{redis: client, pusher: pusher, ids: ids, namespace: namespace, timeout: timeout, dedupeTTL: dedupeTTL, lockTTL: lockTTL, now: time.Now, ownerPrefix: ownerPrefix}, nil
}

func (p *KafkaMessagePublisher) Publish(ctx context.Context, proposed CanonicalMessage) (CanonicalMessage, bool, error) {
	base := p.baseKey(proposed.SenderID, proposed.ClientMessageID)
	proposalKey, acceptedKey, lockKey := base+":proposal", base+":accepted", base+":lock"
	if accepted, found, err := p.loadAccepted(ctx, acceptedKey, proposed); err != nil {
		return CanonicalMessage{}, false, err
	} else if found {
		return accepted, true, nil
	}
	now := p.now().UTC()
	eventCandidate := event.NewMessage("message-event-"+strconv.FormatInt(p.ids.NextID(), 10), proposed.ClientMessageID, proposed.ClientMessageID, now, proposed)
	candidateBytes, err := event.EncodeMessage(eventCandidate)
	if err != nil {
		return CanonicalMessage{}, false, err
	}
	if _, err = p.redis.SetNX(ctx, proposalKey, candidateBytes, p.dedupeTTL).Result(); err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("reserve canonical message proposal: %w", err)
	}
	proposalBytes, err := p.redis.Get(ctx, proposalKey).Bytes()
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("load canonical message proposal: %w", err)
	}
	canonicalEvent, err := event.DecodeMessage(proposalBytes)
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("load canonical message proposal: %w", err)
	}
	if !sameMessageIntent(canonicalEvent.Payload, proposed) {
		return CanonicalMessage{}, false, ErrClientIDConflict
	}
	owner := p.ownerPrefix + "-" + strconv.FormatInt(p.ids.NextID(), 10)
	locked, err := p.redis.SetNX(ctx, lockKey, owner, p.lockTTL).Result()
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("acquire canonical publish lease: %w", err)
	}
	if !locked {
		return canonicalEvent.Payload, true, ErrPublishInProgress
	}
	defer func() {
		_ = unlockPublishScript.Run(context.WithoutCancel(ctx), p.redis, []string{lockKey}, owner).Err()
	}()
	if accepted, found, checkErr := p.loadAccepted(ctx, acceptedKey, proposed); checkErr != nil {
		return CanonicalMessage{}, false, checkErr
	} else if found {
		return accepted, true, nil
	}
	publishCtx, cancel := context.WithTimeout(ctx, p.timeout)
	err = p.pusher.KPushBytes(publishCtx, event.MessageTopic, canonicalEvent.KafkaKey(), proposalBytes)
	cancel()
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("%w: publish canonical message: %w", ErrPublisherUnavailable, err)
	}
	if err = p.redis.Set(ctx, acceptedKey, proposalBytes, p.dedupeTTL).Err(); err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("record canonical message acceptance: %w", err)
	}
	return canonicalEvent.Payload, false, nil
}

func (p *KafkaMessagePublisher) loadAccepted(ctx context.Context, key string, proposed CanonicalMessage) (CanonicalMessage, bool, error) {
	payload, err := p.redis.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return CanonicalMessage{}, false, nil
	}
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("check canonical message acceptance: %w", err)
	}
	accepted, err := event.DecodeMessage(payload)
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("decode canonical message acceptance: %w", err)
	}
	if !sameMessageIntent(accepted.Payload, proposed) {
		return CanonicalMessage{}, false, ErrClientIDConflict
	}
	return accepted.Payload, true, nil
}

func (p *KafkaMessagePublisher) baseKey(senderID int64, clientID string) string {
	digest := sha256.Sum256([]byte(clientID))
	return p.namespace + ":message:dedupe:" + strconv.FormatInt(senderID, 10) + ":" + hex.EncodeToString(digest[:16])
}

func sameMessageIntent(left, right CanonicalMessage) bool {
	return left.ClientMessageID == right.ClientMessageID && left.SessionID == right.SessionID && left.SessionType == right.SessionType && left.SenderID == right.SenderID && left.ReceiverID == right.ReceiverID && left.MessageType == right.MessageType && left.Content == right.Content && left.ReplyMessageID == right.ReplyMessageID
}
