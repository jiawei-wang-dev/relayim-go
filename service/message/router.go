package message

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	redis "github.com/redis/go-redis/v9"
)

var ErrGroupRoutingLimit = errors.New("group routing exceeds configured maximum")

type OnlineRoute struct {
	UserID, ExpiresAt               int64
	NodeID, ConnectionID, SessionID string
}

type RouteResolver interface {
	Resolve(context.Context, int64) (OnlineRoute, bool, error)
}

type GroupMemberSource interface {
	MemberIDs(context.Context, int64) ([]int64, error)
}

type Delivery struct {
	MessageID, UserID               int64
	NodeID, ConnectionID, EventJSON string
}

type DeliveryStream interface {
	Add(context.Context, Delivery) error
}

type RedisRouteResolver struct {
	client redis.UniversalClient
	prefix string
	now    func() time.Time
}

func NewRedisRouteResolver(client redis.UniversalClient, namespace string) (*RedisRouteResolver, error) {
	if client == nil || strings.TrimSpace(namespace) == "" {
		return nil, errors.New("route resolver dependencies are required")
	}
	return &RedisRouteResolver{client: client, prefix: strings.Trim(namespace, ":") + ":ws:user:", now: time.Now}, nil
}

func (r *RedisRouteResolver) Resolve(ctx context.Context, userID int64) (OnlineRoute, bool, error) {
	key := r.prefix + strconv.FormatInt(userID, 10)
	values, err := r.client.HMGet(ctx, key, "nodeId", "connectionId", "sessionId", "expiresAt").Result()
	if err != nil {
		return OnlineRoute{}, false, fmt.Errorf("resolve realtime route: %w", err)
	}
	if len(values) != 4 || values[0] == nil || values[1] == nil || values[3] == nil {
		return OnlineRoute{}, false, nil
	}
	nodeID, _ := values[0].(string)
	connectionID, _ := values[1].(string)
	sessionID, _ := values[2].(string)
	expiresAt, parseErr := strconv.ParseInt(fmt.Sprint(values[3]), 10, 64)
	if parseErr != nil || nodeID == "" || connectionID == "" || expiresAt <= r.now().UTC().UnixMilli() {
		return OnlineRoute{}, false, nil
	}
	ttl, err := r.client.PTTL(ctx, key).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return OnlineRoute{}, false, fmt.Errorf("check realtime route lease: %w", err)
	}
	if ttl <= 0 {
		return OnlineRoute{}, false, nil
	}
	return OnlineRoute{UserID: userID, NodeID: nodeID, ConnectionID: connectionID, SessionID: sessionID, ExpiresAt: expiresAt}, true, nil
}

type RedisDeliveryStream struct {
	client    redis.UniversalClient
	namespace string
}

func NewRedisDeliveryStream(client redis.UniversalClient, namespace string) (*RedisDeliveryStream, error) {
	if client == nil || strings.TrimSpace(namespace) == "" {
		return nil, errors.New("delivery stream dependencies are required")
	}
	return &RedisDeliveryStream{client: client, namespace: strings.Trim(namespace, ":")}, nil
}

func (s *RedisDeliveryStream) Key(nodeID string) string {
	return s.namespace + ":realtime:deliver:" + nodeID
}

// Kafka may replay after a rebalance or a lost commit response. Keep the
// enqueue receipt after Realtime XACK/XDEL, so a replay cannot recreate the
// already-delivered entry. The bounded window matches default publish dedupe.
const deliveryEnqueueDedupeTTL = 7 * 24 * time.Hour

var appendDeliveryOnce = redis.NewScript(`
if redis.call('EXISTS', KEYS[2]) == 1 then
 return 0
end
redis.call('XADD', KEYS[1], '*',
 'messageId', ARGV[1], 'userId', ARGV[2],
 'connectionId', ARGV[3], 'event', ARGV[4])
redis.call('SET', KEYS[2], '1', 'PX', ARGV[5])
return 1
`)

func (s *RedisDeliveryStream) dedupeKey(delivery Delivery) string {
	// Include event bytes: chat messages and receipt notifications can share a
	// messageId. A new connection must also remain eligible for delivery.
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s:%s",
		delivery.MessageID, delivery.UserID, delivery.ConnectionID, delivery.EventJSON)))
	return s.Key(delivery.NodeID) + ":enqueued:" + hex.EncodeToString(digest[:])
}

func (s *RedisDeliveryStream) Add(ctx context.Context, delivery Delivery) error {
	if delivery.MessageID <= 0 || delivery.UserID <= 0 || delivery.NodeID == "" || delivery.ConnectionID == "" || delivery.EventJSON == "" {
		return errors.New("delivery stream entry is invalid")
	}
	_, err := appendDeliveryOnce.Run(ctx, s.client,
		[]string{s.Key(delivery.NodeID), s.dedupeKey(delivery)},
		delivery.MessageID, delivery.UserID, delivery.ConnectionID,
		delivery.EventJSON, deliveryEnqueueDedupeTTL.Milliseconds()).Result()
	if err != nil {
		return fmt.Errorf("append realtime delivery: %w", err)
	}
	return nil
}

type RPCGroupMemberSource struct{ client pb.UserRpcClient }

func NewRPCGroupMemberSource(client pb.UserRpcClient) (*RPCGroupMemberSource, error) {
	if client == nil {
		return nil, errors.New("group member RPC client is required")
	}
	return &RPCGroupMemberSource{client: client}, nil
}

func (s *RPCGroupMemberSource) MemberIDs(ctx context.Context, sessionID int64) ([]int64, error) {
	response, err := s.client.GetGroupMemberIds(ctx, &pb.SessionIdReq{SessionId: sessionID})
	if err != nil {
		return nil, err
	}
	return response.UserIds, nil
}

type RouteHandler struct {
	routes          RouteResolver
	members         GroupMemberSource
	stream          DeliveryStream
	dlq             DeadLetterRecorder
	maxGroupMembers int
	metrics         *relaymetrics.Metrics
}

func NewRouteHandler(routes RouteResolver, members GroupMemberSource, stream DeliveryStream, dlq DeadLetterRecorder, maxGroupMembers int, metric ...*relaymetrics.Metrics) (*RouteHandler, error) {
	if routes == nil || members == nil || stream == nil || dlq == nil || maxGroupMembers < 1 {
		return nil, errors.New("message route handler dependencies are required")
	}
	h := &RouteHandler{routes: routes, members: members, stream: stream, dlq: dlq, maxGroupMembers: maxGroupMembers}
	if len(metric) > 0 {
		h.metrics = metric[0]
	}
	return h, nil
}

func (h *RouteHandler) Handle(ctx context.Context, payload []byte) error {
	eventType, typeErr := event.DecodeEventType(payload)
	if typeErr == nil && (eventType == event.DeliveryAckEventType || eventType == event.ReadAckEventType) {
		// Receipt notifications are routed only after the Store Group has
		// persisted the receipt/cursor. The ordinary Route Group must not fan
		// out the request event itself.
		return nil
	}
	messageEvent, err := event.DecodeMessage(payload)
	if err != nil {
		err = h.dlq.Record(ctx, DeadLetter{Source: "message-route", Topic: event.MessageTopic, Group: event.RouteConsumerGroup, EventType: event.MessageEventType, EventVersion: event.MessageEventVersion, ErrorCode: "INVALID_EVENT", ErrorMessage: "canonical message event rejected", Payload: payload})
		if h.metrics != nil {
			h.metrics.MessageRoute(map[bool]string{true: "dlq", false: "failed"}[err == nil])
		}
		return err
	}
	targets, err := h.targets(ctx, messageEvent.Payload)
	if errors.Is(err, ErrGroupRoutingLimit) {
		err = h.dlq.Record(ctx, DeadLetter{Source: "message-route", Topic: event.MessageTopic, Group: event.RouteConsumerGroup, EventID: messageEvent.EventID, EventType: messageEvent.EventType, EventVersion: messageEvent.Version, ErrorCode: "GROUP_LIMIT", ErrorMessage: "group routing maximum exceeded", Payload: payload})
		if h.metrics != nil {
			result := "failed"
			if err == nil {
				result = "dlq"
				h.metrics.DeadLetter(messageEvent.EventType, "rate_limited")
			}
			h.metrics.MessageRoute(result)
		}
		return err
	}
	if err != nil {
		if h.metrics != nil {
			h.metrics.MessageRoute("failed")
		}
		return err
	}
	// Legacy events may predate canonical millisecond timestamps. Preserve
	// their Kafka identity while projecting SQL precision to the websocket.
	messageEvent.Payload.CreatedTime = event.MessageTime(messageEvent.Payload.CreatedTime)
	payload, err = event.EncodeMessage(messageEvent)
	if err != nil {
		return err
	}
	for _, userID := range targets {
		route, online, resolveErr := h.routes.Resolve(ctx, userID)
		if resolveErr != nil {
			if h.metrics != nil {
				h.metrics.MessageRoute("failed")
			}
			return resolveErr
		}
		if !online {
			continue
		}
		if err = h.stream.Add(ctx, Delivery{MessageID: messageEvent.Payload.MessageID, UserID: userID, NodeID: route.NodeID, ConnectionID: route.ConnectionID, EventJSON: string(payload)}); err != nil {
			if h.metrics != nil {
				h.metrics.MessageRoute("failed")
			}
			return err
		}
	}
	if h.metrics != nil {
		h.metrics.MessageRoute("success")
	}
	return nil
}

func (h *RouteHandler) targets(ctx context.Context, payload event.MessagePayload) ([]int64, error) {
	if payload.SessionType == 0 {
		return []int64{payload.ReceiverID}, nil
	}
	members, err := h.members.MemberIDs(ctx, payload.SessionID)
	if err != nil {
		return nil, fmt.Errorf("batch group routing membership: %w", err)
	}
	if len(members) > h.maxGroupMembers {
		return nil, fmt.Errorf("%w: %d", ErrGroupRoutingLimit, h.maxGroupMembers)
	}
	targets := make([]int64, 0, len(members))
	seen := make(map[int64]struct{}, len(members))
	for _, userID := range members {
		if userID <= 0 || userID == payload.SenderID {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		targets = append(targets, userID)
	}
	return targets, nil
}
