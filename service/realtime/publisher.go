package realtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	redis "github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	ErrPublishInProgress = errors.New("message publish for clientMessageId is in progress")
	ErrClientIDConflict  = errors.New("clientMessageId was already used for different message content")
)

type CanonicalPusher interface {
	KPushBytes(context.Context, string, string, []byte) error
}

type MessageIdentityStore interface {
	Reserve(context.Context, []byte) ([]byte, bool, error)
}

type RPCMessageIdentityStore struct {
	Client pb.UserRpcClient
	Signer *auth.IdentitySigner
}

func (s RPCMessageIdentityStore) Reserve(ctx context.Context, proposal []byte) ([]byte, bool, error) {
	identity, err := auth.GetIdentity(ctx)
	if err != nil {
		return nil, false, err
	}
	ctx, err = s.Signer.SignRPC(ctx, pb.UserRpc_ReserveMessageIdentity_FullMethodName, proposal, identity)
	if err != nil {
		return nil, false, err
	}
	result, err := s.Client.ReserveMessageIdentity(ctx, &pb.ReserveMessageIdentityReq{ProposedEvent: proposal})
	if status.Code(err) == codes.AlreadyExists {
		return nil, false, ErrClientIDConflict
	}
	if status.Code(err) == codes.InvalidArgument {
		return nil, false, chatmsg.ErrInvalid
	}
	if status.Code(err) == codes.FailedPrecondition {
		return nil, false, ErrInvalidReplyTarget
	}
	if err != nil {
		return nil, false, err
	}
	return result.CanonicalEvent, result.Stored, nil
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
	identities  MessageIdentityStore
}

var unlockPublishScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
return redis.call('DEL', KEYS[1])`)

func NewKafkaMessagePublisher(client redis.UniversalClient, pusher CanonicalPusher, ids MessageIDGenerator, namespace, ownerPrefix string, timeout, dedupeTTL, lockTTL time.Duration, identities MessageIdentityStore) (*KafkaMessagePublisher, error) {
	if client == nil || pusher == nil || ids == nil || identities == nil || namespace == "" || ownerPrefix == "" || timeout <= 0 || dedupeTTL <= lockTTL || lockTTL <= timeout {
		return nil, errors.New("invalid canonical message publisher dependencies")
	}
	return &KafkaMessagePublisher{redis: client, pusher: pusher, ids: ids, namespace: namespace, timeout: timeout, dedupeTTL: dedupeTTL, lockTTL: lockTTL, now: time.Now, ownerPrefix: ownerPrefix, identities: identities}, nil
}

func (p *KafkaMessagePublisher) Publish(ctx context.Context, proposed CanonicalMessage) (CanonicalMessage, bool, error) {
	proposed.CreatedTime = event.MessageTime(proposed.CreatedTime)
	base := p.baseKey(proposed.SenderID, proposed.ClientMessageID)
	// Legacy acceptance cache entries may predate broker-confirmed writes.
	// Revalidate them through the durable identity + confirmed producer path.
	acceptedKey, lockKey := base+":accepted:v2", base+":lock"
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
	owner := p.ownerPrefix + "-" + strconv.FormatInt(p.ids.NextID(), 10)
	locked, err := p.redis.SetNX(ctx, lockKey, owner, p.lockTTL).Result()
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("acquire canonical publish lease: %w", err)
	}
	if !locked {
		return CanonicalMessage{}, true, ErrPublishInProgress
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.timeout)
		defer cancel()
		_ = unlockPublishScript.Run(unlockCtx, p.redis, []string{lockKey}, owner).Err()
	}()
	if accepted, found, checkErr := p.loadAccepted(ctx, acceptedKey, proposed); checkErr != nil {
		return CanonicalMessage{}, false, checkErr
	} else if found {
		return accepted, true, nil
	}
	proposalBytes, stored, err := p.identities.Reserve(ctx, candidateBytes)
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("reserve durable message identity: %w", err)
	}
	canonicalEvent, err := event.DecodeMessage(proposalBytes)
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("decode durable message identity: %w", err)
	}
	if !sameMessageIntent(canonicalEvent.Payload, proposed) {
		return CanonicalMessage{}, false, ErrClientIDConflict
	}
	if stored {
		_ = p.redis.Set(ctx, acceptedKey, proposalBytes, p.dedupeTTL).Err()
		return clientMessage(canonicalEvent.Payload), true, nil
	}
	publishCtx, cancel := context.WithTimeout(ctx, p.timeout)
	err = p.pusher.KPushBytes(publishCtx, event.MessageTopic, canonicalEvent.KafkaKey(), proposalBytes)
	cancel()
	if err != nil {
		return CanonicalMessage{}, false, fmt.Errorf("%w: publish canonical message: %w", ErrPublisherUnavailable, err)
	}
	_ = p.redis.Set(ctx, acceptedKey, proposalBytes, p.dedupeTTL).Err()
	return clientMessage(canonicalEvent.Payload), false, nil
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
	return clientMessage(accepted.Payload), true, nil
}

func clientMessage(message CanonicalMessage) CanonicalMessage {
	// Do not rewrite a reserved legacy event before publishing it. Only its
	// client projection uses SQL precision, matching Route and History.
	message.CreatedTime = event.MessageTime(message.CreatedTime)
	return message
}

func (p *KafkaMessagePublisher) baseKey(senderID int64, clientID string) string {
	digest := sha256.Sum256([]byte(clientID))
	return p.namespace + ":message:dedupe:" + strconv.FormatInt(senderID, 10) + ":" + hex.EncodeToString(digest[:16])
}

func sameMessageIntent(left, right CanonicalMessage) bool {
	return left.ClientMessageID == right.ClientMessageID && left.SessionID == right.SessionID && left.SessionType == right.SessionType && left.SenderID == right.SenderID && left.ReceiverID == right.ReceiverID && left.MessageType == right.MessageType && left.Content == right.Content && left.ReplyMessageID == right.ReplyMessageID
}
