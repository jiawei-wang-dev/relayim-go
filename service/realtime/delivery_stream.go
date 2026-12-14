package realtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

const DeliveryConsumerGroup = "relayim-realtime-delivery-v1"

type DeliveryConsumerConfig struct {
	Namespace, NodeID, ConsumerName string
	ReadBlock, ClaimIdle            time.Duration
	BatchSize, MaxDeliveries        int64
}

func (c DeliveryConsumerConfig) Validate() error {
	if strings.TrimSpace(c.Namespace) == "" || strings.TrimSpace(c.NodeID) == "" || strings.TrimSpace(c.ConsumerName) == "" || c.ReadBlock <= 0 || c.ClaimIdle <= c.ReadBlock || c.BatchSize < 1 || c.BatchSize > 500 || c.MaxDeliveries < 1 {
		return errors.New("invalid Realtime delivery consumer configuration")
	}
	return nil
}

type DeliveryConsumer struct {
	client      redis.UniversalClient
	manager     *ChannelManager
	routes      RouteStore
	config      DeliveryConsumerConfig
	stream      string
	dlq         string
	ready       atomic.Bool
	metrics     *relaymetrics.Metrics
	claimCursor string
}

func NewDeliveryConsumer(client redis.UniversalClient, manager *ChannelManager, config DeliveryConsumerConfig, metric ...*relaymetrics.Metrics) (*DeliveryConsumer, error) {
	if client == nil || manager == nil {
		return nil, errors.New("Realtime delivery consumer dependencies are required")
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	prefix := strings.Trim(config.Namespace, ":") + ":realtime:deliver:"
	routes, err := NewRedisRouteStore(client, config.Namespace)
	if err != nil {
		return nil, err
	}
	c := &DeliveryConsumer{client: client, manager: manager, routes: routes, config: config, stream: prefix + config.NodeID, dlq: prefix + "dlq:" + config.NodeID}
	if len(metric) > 0 {
		c.metrics = metric[0]
	}
	return c, nil
}

func (c *DeliveryConsumer) Ready() bool        { return c.ready.Load() }
func (c *DeliveryConsumer) StreamName() string { return c.stream }

func (c *DeliveryConsumer) Initialize(ctx context.Context) error {
	if err := c.client.XGroupCreateMkStream(ctx, c.stream, DeliveryConsumerGroup, "0").Err(); err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("initialize Realtime delivery consumer group: %w", err)
	}
	c.ready.Store(true)
	return nil
}

func (c *DeliveryConsumer) Run(ctx context.Context) error {
	if !c.ready.Load() {
		if err := c.Initialize(ctx); err != nil {
			return err
		}
	}
	defer c.ready.Store(false)
	nextClaim := time.Now()
	for {
		if !time.Now().Before(nextClaim) {
			if err := c.claimPending(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			nextClaim = time.Now().Add(c.config.ClaimIdle / 2)
		}
		streams, err := c.client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: DeliveryConsumerGroup, Consumer: c.config.ConsumerName, Streams: []string{c.stream, ">"}, Count: c.config.BatchSize, Block: c.config.ReadBlock}).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("read Realtime delivery stream: %w", err)
		}
		for _, stream := range streams {
			for _, message := range stream.Messages {
				if err = c.process(ctx, message); err != nil {
					return err
				}
			}
		}
	}
}

func (c *DeliveryConsumer) claimPending(ctx context.Context) error {
	start := c.claimCursor
	if start == "" {
		start = "0-0"
	}
	// Empty results can still carry a forward cursor. Bound each pass so a
	// large PEL cannot starve new deliveries, and resume its scan next tick.
	for batch := 0; batch < 32; batch++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		messages, next, err := c.client.XAutoClaim(ctx, &redis.XAutoClaimArgs{Stream: c.stream, Group: DeliveryConsumerGroup, Consumer: c.config.ConsumerName, MinIdle: c.config.ClaimIdle, Start: start, Count: c.config.BatchSize}).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			if c.metrics != nil {
				c.metrics.StreamClaim(c.stream, "failed")
			}
			return fmt.Errorf("claim pending Realtime deliveries: %w", err)
		}
		for _, message := range messages {
			if err = c.process(ctx, message); err != nil {
				return err
			}
		}
		if c.metrics != nil {
			if len(messages) == 0 {
				c.metrics.StreamClaim(c.stream, "empty")
			} else {
				c.metrics.StreamClaim(c.stream, "success")
			}
		}
		c.claimCursor = next
		if next == "0-0" || next == start {
			return nil
		}
		start = next
	}
	return nil
}

func (c *DeliveryConsumer) process(ctx context.Context, message redis.XMessage) error {
	started := time.Now()
	delivery, err := parseStreamDelivery(message.Values)
	if err != nil {
		if dlqErr := c.deadLetterAndAck(ctx, message, 0, "INVALID_STREAM_ENTRY"); dlqErr != nil {
			return dlqErr
		}
		if c.metrics != nil {
			c.metrics.ObserveDelivery(c.config.NodeID, "failed", time.Since(started))
		}
		return nil
	}
	connection, online := c.manager.Get(delivery.UserID)
	if !online || connection.ID() != delivery.ConnectionID {
		owned, ownershipErr := c.routes.Owned(ctx, delivery.UserID, delivery.ConnectionID)
		if ownershipErr != nil {
			if c.metrics != nil {
				c.metrics.ObserveDelivery(c.config.NodeID, "failed", time.Since(started))
			}
			return fmt.Errorf("inspect Realtime route ownership: %w", ownershipErr)
		}
		if owned {
			// Route publication is the final handshake step. Keep the delivery
			// Pending until the matching local connection becomes ready.
			if c.metrics != nil {
				c.metrics.ObserveDelivery(c.config.NodeID, "pending", time.Since(started))
			}
			return nil
		}
		err = c.ack(ctx, message.ID)
		if c.metrics != nil {
			if err == nil {
				c.metrics.ObserveDelivery(c.config.NodeID, "offline", time.Since(started))
			} else {
				c.metrics.ObserveDelivery(c.config.NodeID, "failed", time.Since(started))
			}
		}
		return err
	}
	if err = connection.Enqueue([]byte(delivery.EventJSON)); err == nil {
		if c.metrics != nil {
			c.metrics.ObserveDelivery(c.config.NodeID, "success", time.Since(started))
		}
		err = c.ack(ctx, message.ID)
		return err
	}
	pending, pendingErr := c.client.XPendingExt(ctx, &redis.XPendingExtArgs{Stream: c.stream, Group: DeliveryConsumerGroup, Start: message.ID, End: message.ID, Count: 1}).Result()
	if pendingErr != nil {
		if c.metrics != nil {
			c.metrics.ObserveDelivery(c.config.NodeID, "failed", time.Since(started))
		}
		return fmt.Errorf("inspect pending Realtime delivery: %w", pendingErr)
	}
	if len(pending) > 0 && pending[0].RetryCount >= c.config.MaxDeliveries {
		if c.metrics != nil {
			c.metrics.ObserveDelivery(c.config.NodeID, "failed", time.Since(started))
		}
		return c.deadLetterAndAck(ctx, message, delivery.MessageID, "DELIVERY_RETRY_EXHAUSTED")
	}
	if c.metrics != nil {
		c.metrics.ObserveDelivery(c.config.NodeID, "pending", time.Since(started))
	}
	return nil
}

// One stream, one delivery group: once this stage completes, remove both the
// pending reference and entry atomically. A pipeline is not atomic, and an
// XACK followed by a failed XDEL would leave an entry no consumer can reclaim.
var acknowledgeDelivery = redis.NewScript(`
redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
return redis.call('XDEL', KEYS[1], ARGV[2])`)

func (c *DeliveryConsumer) ack(ctx context.Context, id string) error {
	if err := acknowledgeDelivery.Run(ctx, c.client, []string{c.stream}, DeliveryConsumerGroup, id).Err(); err != nil {
		return fmt.Errorf("ack and remove Realtime delivery: %w", err)
	}
	return nil
}

// Only the current pending owner may dead-letter an entry. Check ownership
// in the same script so a reclaim or replay cannot race the DLQ append.
// Write first: if XADD fails, the original delivery must remain pending.
var deadLetterDelivery = redis.NewScript(`
local pending = redis.call('XPENDING', KEYS[1], ARGV[1], ARGV[2], ARGV[2], 1)
if #pending == 0 or pending[1][2] ~= ARGV[3] then
    return 0
end
redis.call('XADD', KEYS[2], 'MAXLEN', '~', 10000, '*',
    'streamEntryId', ARGV[2], 'messageId', ARGV[4], 'reason', ARGV[5],
    'payloadDigest', ARGV[6], 'failedAt', ARGV[7])
redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
return redis.call('XDEL', KEYS[1], ARGV[2])`)

func (c *DeliveryConsumer) deadLetterAndAck(ctx context.Context, message redis.XMessage, messageID int64, reason string) error {
	digest := sha256.Sum256([]byte(fmt.Sprint(message.Values["event"])))
	err := deadLetterDelivery.Run(ctx, c.client, []string{c.stream, c.dlq},
		DeliveryConsumerGroup, message.ID, c.config.ConsumerName, messageID, reason,
		hex.EncodeToString(digest[:]), time.Now().UTC().Format(time.RFC3339Nano)).Err()
	if err != nil {
		return fmt.Errorf("dead-letter and remove Realtime delivery: %w", err)
	}
	return nil
}

type streamDelivery struct {
	MessageID, UserID       int64
	ConnectionID, EventJSON string
}

func parseStreamDelivery(values map[string]any) (streamDelivery, error) {
	messageID, err := strconv.ParseInt(fmt.Sprint(values["messageId"]), 10, 64)
	if err != nil || messageID <= 0 {
		return streamDelivery{}, errors.New("invalid messageId")
	}
	userID, err := strconv.ParseInt(fmt.Sprint(values["userId"]), 10, 64)
	connectionID := fmt.Sprint(values["connectionId"])
	eventJSON := fmt.Sprint(values["event"])
	if err != nil || userID <= 0 || connectionID == "" {
		return streamDelivery{}, errors.New("invalid delivery identity")
	}
	if err = event.ValidateRealtimeDelivery([]byte(eventJSON), messageID); err != nil {
		return streamDelivery{}, errors.New("invalid Realtime delivery event")
	}
	return streamDelivery{MessageID: messageID, UserID: userID, ConnectionID: connectionID, EventJSON: eventJSON}, nil
}
