package redpacket

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	redis "github.com/redis/go-redis/v9"
)

const ClaimRelayGroup = "relayim-redpacket-claim-relay-v1"

type ClaimRelayConfig struct {
	ConsumerName             string
	ReadBlock, ClaimIdle     time.Duration
	BatchSize, MaxDeliveries int64
}
type ClaimRelay struct {
	client    redis.UniversalClient
	keys      KeyBuilder
	publisher MessagePublisher
	failures  ClaimFailurePersister
	config    ClaimRelayConfig
	ready     atomic.Bool
	metrics   *relaymetrics.Metrics
}

func NewClaimRelay(client redis.UniversalClient, keys KeyBuilder, publisher MessagePublisher, failures ClaimFailurePersister, config ClaimRelayConfig, metric ...*relaymetrics.Metrics) (*ClaimRelay, error) {
	if client == nil || publisher == nil || failures == nil || strings.TrimSpace(config.ConsumerName) == "" || config.ReadBlock <= 0 || config.ClaimIdle <= config.ReadBlock || config.BatchSize < 1 || config.BatchSize > 500 || config.MaxDeliveries < 1 {
		return nil, errors.New("invalid red packet claim relay configuration")
	}
	r := &ClaimRelay{client: client, keys: keys, publisher: publisher, failures: failures, config: config}
	if len(metric) > 0 {
		r.metrics = metric[0]
	}
	return r, nil
}
func (r *ClaimRelay) Ready() bool { return r.ready.Load() }
func (r *ClaimRelay) Initialize(ctx context.Context) error {
	if err := r.client.XGroupCreateMkStream(ctx, r.keys.ReceiveStream(), ClaimRelayGroup, "0").Err(); err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("initialize red packet claim relay: %w", err)
	}
	r.ready.Store(true)
	return nil
}
func (r *ClaimRelay) Run(ctx context.Context) error {
	if !r.ready.Load() {
		if err := r.Initialize(ctx); err != nil {
			return err
		}
	}
	defer r.ready.Store(false)
	nextClaim := time.Now()
	for {
		if !time.Now().Before(nextClaim) {
			if err := r.claimPending(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			nextClaim = time.Now().Add(r.config.ClaimIdle / 2)
		}
		streams, err := r.client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: ClaimRelayGroup, Consumer: r.config.ConsumerName, Streams: []string{r.keys.ReceiveStream(), ">"}, Count: r.config.BatchSize, Block: r.config.ReadBlock}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("read red packet claim stream: %w", err)
		}
		for _, stream := range streams {
			for _, message := range stream.Messages {
				if err = r.process(ctx, message); err != nil {
					return err
				}
			}
		}
	}
}
func (r *ClaimRelay) claimPending(ctx context.Context) error {
	start := "0-0"
	for {
		messages, next, err := r.client.XAutoClaim(ctx, &redis.XAutoClaimArgs{Stream: r.keys.ReceiveStream(), Group: ClaimRelayGroup, Consumer: r.config.ConsumerName, MinIdle: r.config.ClaimIdle, Start: start, Count: r.config.BatchSize}).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			if r.metrics != nil {
				r.metrics.StreamClaim(r.keys.ReceiveStream(), "failed")
			}
			return fmt.Errorf("reclaim red packet claims: %w", err)
		}
		for _, message := range messages {
			if err = r.process(ctx, message); err != nil {
				return err
			}
		}
		if r.metrics != nil {
			if len(messages) == 0 {
				r.metrics.StreamClaim(r.keys.ReceiveStream(), "empty")
			} else {
				r.metrics.StreamClaim(r.keys.ReceiveStream(), "success")
			}
		}
		if len(messages) == 0 || next == "0-0" || next == start {
			return nil
		}
		start = next
	}
}
func (r *ClaimRelay) process(ctx context.Context, message redis.XMessage) error {
	payload, err := parseClaim(message.Values)
	if err != nil {
		return r.deadLetter(ctx, message.ID, "INVALID_CLAIM")
	}
	claimed := event.NewRedPacketClaimed(payload.ClaimID, payload.ReceivedAt, payload)
	encoded, err := event.EncodeRedPacketClaimed(claimed)
	if err != nil {
		return err
	}
	if err = r.publisher.KPushBytes(ctx, event.RedPacketClaimedTopic, claimed.KafkaKey(), encoded); err != nil {
		pending, pendingErr := r.client.XPendingExt(ctx, &redis.XPendingExtArgs{Stream: r.keys.ReceiveStream(), Group: ClaimRelayGroup, Start: message.ID, End: message.ID, Count: 1}).Result()
		if pendingErr != nil {
			return errors.Join(fmt.Errorf("publish red packet claim: %w", err), pendingErr)
		}
		if len(pending) > 0 && pending[0].RetryCount >= r.config.MaxDeliveries {
			failure := ClaimFailure{ClaimID: payload.ClaimID, RedPacketID: payload.RedPacketID, ReceiverID: payload.ReceiverID, Amount: payload.Amount, ReceivedAt: payload.ReceivedAt, EventVersion: event.RedPacketEventVersion, OriginalStreamID: message.ID, RetryReason: "KAFKA_RETRY_EXHAUSTED", RetryCount: pending[0].RetryCount}
			if saveErr := r.failures.SaveClaimFailure(ctx, failure); saveErr != nil {
				return errors.Join(fmt.Errorf("publish red packet claim: %w", err), fmt.Errorf("persist replayable red packet claim: %w", saveErr))
			}
			return r.ackAndDelete(ctx, message.ID)
		}
		return fmt.Errorf("publish red packet claim: %w", err)
	}
	return r.ackAndDelete(ctx, message.ID)
}
func (r *ClaimRelay) ackAndDelete(ctx context.Context, messageID string) error {
	if err := r.client.XAck(ctx, r.keys.ReceiveStream(), ClaimRelayGroup, messageID).Err(); err != nil {
		return fmt.Errorf("ACK red packet claim stream: %w", err)
	}
	return r.client.XDel(ctx, r.keys.ReceiveStream(), messageID).Err()
}
func (r *ClaimRelay) deadLetter(ctx context.Context, messageID, reason string) error {
	pipe := r.client.TxPipeline()
	pipe.XAdd(ctx, &redis.XAddArgs{Stream: r.keys.ReceiveDLQ(), Values: map[string]any{"streamMessageId": messageID, "reason": reason, "failedAt": time.Now().UTC().UnixMilli()}})
	pipe.XAck(ctx, r.keys.ReceiveStream(), ClaimRelayGroup, messageID)
	pipe.XDel(ctx, r.keys.ReceiveStream(), messageID)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("dead-letter red packet claim: %w", err)
	}
	return nil
}
func parseClaim(values map[string]any) (event.RedPacketClaimedPayload, error) {
	id := fmt.Sprint(values["claimId"])
	packet, err := strconv.ParseInt(fmt.Sprint(values["redPacketId"]), 10, 64)
	if err != nil {
		return event.RedPacketClaimedPayload{}, err
	}
	receiver, err := strconv.ParseInt(fmt.Sprint(values["receiverId"]), 10, 64)
	if err != nil {
		return event.RedPacketClaimedPayload{}, err
	}
	amount, err := strconv.ParseInt(fmt.Sprint(values["amount"]), 10, 64)
	if err != nil {
		return event.RedPacketClaimedPayload{}, err
	}
	received, err := strconv.ParseInt(fmt.Sprint(values["receivedAt"]), 10, 64)
	if err != nil {
		return event.RedPacketClaimedPayload{}, err
	}
	payload := event.RedPacketClaimedPayload{ClaimID: id, RedPacketID: packet, ReceiverID: receiver, Amount: amount, ReceivedAt: time.UnixMilli(received).UTC()}
	if err := event.NewRedPacketClaimed(id, payload.ReceivedAt, payload).Validate(); err != nil {
		return payload, err
	}
	return payload, nil
}
