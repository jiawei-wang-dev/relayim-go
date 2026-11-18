package realtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	redis "github.com/redis/go-redis/v9"
)

type sequenceIDs struct{ value atomic.Int64 }

func (g *sequenceIDs) NextID() int64 { return g.value.Add(1) }

type fakeRoutes struct {
	mu                    sync.Mutex
	leases                map[int64]RouteLease
	renews                int
	deletes               []string
	fail                  error
	manager               *ChannelManager
	registerObservedLocal bool
	registered            chan struct{}
}

func (r *fakeRoutes) Register(_ context.Context, lease RouteLease, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.registered != nil {
		defer func() {
			select {
			case r.registered <- struct{}{}:
			default:
			}
		}()
	}
	if r.manager != nil {
		connection, ok := r.manager.Get(lease.UserID)
		r.registerObservedLocal = ok && connection.ID() == lease.ConnectionID
	}
	if r.fail != nil {
		return r.fail
	}
	if r.leases == nil {
		r.leases = map[int64]RouteLease{}
	}
	r.leases[lease.UserID] = lease
	return nil
}
func (r *fakeRoutes) setFailure(err error) { r.mu.Lock(); r.fail = err; r.mu.Unlock() }
func (r *fakeRoutes) observedLocal() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registerObservedLocal
}
func (r *fakeRoutes) Owned(_ context.Context, userID int64, connectionID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	lease, ok := r.leases[userID]
	return ok && lease.ConnectionID == connectionID, nil
}
func (r *fakeRoutes) Renew(_ context.Context, userID int64, connectionID string, expires int64, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	lease, ok := r.leases[userID]
	if !ok || lease.ConnectionID != connectionID {
		return ErrRouteOwnershipLost
	}
	lease.ExpiresAt = expires
	r.leases[userID] = lease
	r.renews++
	return nil
}
func (r *fakeRoutes) Delete(_ context.Context, userID int64, connectionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deletes = append(r.deletes, connectionID)
	if lease, ok := r.leases[userID]; ok && lease.ConnectionID == connectionID {
		delete(r.leases, userID)
	}
	return nil
}

type fakeSocket struct {
	closeOnce sync.Once
	closed    chan struct{}
	writes    atomic.Int64
	active    atomic.Int64
	maxActive atomic.Int64
	pong      func(string) error
}

func newFakeSocket() *fakeSocket { return &fakeSocket{closed: make(chan struct{})} }
func (s *fakeSocket) ReadMessage() (int, []byte, error) {
	<-s.closed
	return 0, nil, errors.New("closed")
}
func (s *fakeSocket) WriteMessage(_ int, _ []byte) error {
	active := s.active.Add(1)
	for {
		old := s.maxActive.Load()
		if active <= old || s.maxActive.CompareAndSwap(old, active) {
			break
		}
	}
	time.Sleep(50 * time.Microsecond)
	s.writes.Add(1)
	s.active.Add(-1)
	return nil
}
func (*fakeSocket) SetReadLimit(int64)                          {}
func (*fakeSocket) SetReadDeadline(time.Time) error             { return nil }
func (*fakeSocket) SetWriteDeadline(time.Time) error            { return nil }
func (s *fakeSocket) SetPongHandler(handler func(string) error) { s.pong = handler }
func (s *fakeSocket) Close() error                              { s.closeOnce.Do(func() { close(s.closed) }); return nil }

type noFrames struct{}

func (noFrames) Handle(context.Context, *Connection, []byte) []byte { return nil }

func testConnection(t *testing.T, userID int64, id string, socket Socket, routes RouteStore, queue int) *Connection {
	t.Helper()
	connection, err := NewConnection(context.Background(), ConnectionOptions{UserID: userID, SessionID: "session", ConnectionID: id, NodeID: "node-a", Socket: socket, Routes: routes, Handler: noFrames{}, SendQueueSize: queue, WriteWait: time.Second, PongWait: time.Hour, PingPeriod: time.Hour / 2, LeaseTTL: 2 * time.Hour, LeaseRenew: time.Hour, MaxMessageBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	return connection
}

func TestChannelManagerReplacementUsesCompareDelete(t *testing.T) {
	routes := &fakeRoutes{}
	manager := NewChannelManager()
	old := testConnection(t, 7, "old", newFakeSocket(), routes, 1)
	next := testConnection(t, 7, "new", newFakeSocket(), routes, 1)
	manager.Register(old)
	if replaced := manager.Register(next); replaced != old {
		t.Fatal("old connection was not returned")
	}
	select {
	case <-old.Done():
	case <-time.After(time.Second):
		t.Fatal("old connection was not closed")
	}
	if manager.Remove(7, "old") {
		t.Fatal("old cleanup removed the new connection")
	}
	current, ok := manager.Get(7)
	if !ok || current != next {
		t.Fatal("new connection is missing")
	}
	if !manager.Remove(7, "new") || manager.Count() != 0 {
		t.Fatal("new connection compare-delete failed")
	}
}

func TestChannelManagerMetricsReplacementAndRollback(t *testing.T) {
	registry := prometheus.NewRegistry()
	metric, err := relaymetrics.New("relayim-realtime", registry)
	if err != nil {
		t.Fatal(err)
	}
	manager := NewChannelManager(metric)
	routes := &fakeRoutes{}
	old := testConnection(t, 7, "old-metric", newFakeSocket(), routes, 1)
	next := testConnection(t, 7, "next-metric", newFakeSocket(), routes, 1)
	manager.Register(old)
	manager.Register(next)
	if !manager.Rollback(7, "next-metric") {
		t.Fatal("rollback did not remove current connection")
	}
	expected := `
# HELP relayim_websocket_connections Current registered WebSocket connections.
# TYPE relayim_websocket_connections gauge
relayim_websocket_connections{node="node-a"} 0
# HELP relayim_websocket_disconnect_total WebSocket disconnects by bounded reason.
# TYPE relayim_websocket_disconnect_total counter
relayim_websocket_disconnect_total{node="node-a",reason="replaced"} 1
`
	if err = testutil.GatherAndCompare(registry, bytes.NewBufferString(expected), "relayim_websocket_connections", "relayim_websocket_disconnect_total"); err != nil {
		t.Fatal(err)
	}
}

func TestWritePumpIsOnlyWriterUnderConcurrentEnqueue(t *testing.T) {
	socket := newFakeSocket()
	connection := testConnection(t, 8, "writer", socket, &fakeRoutes{leases: map[int64]RouteLease{8: {UserID: 8, ConnectionID: "writer"}}}, 512)
	done := make(chan struct{})
	go func() { connection.Run(); close(done) }()
	var group sync.WaitGroup
	for index := 0; index < 100; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := connection.Enqueue([]byte(`{"type":"test"}`)); err != nil {
				t.Errorf("enqueue: %v", err)
			}
		}()
	}
	group.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for socket.writes.Load() < 100 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	connection.Close()
	<-done
	if socket.writes.Load() < 100 {
		t.Fatalf("wrote %d frames, want at least 100", socket.writes.Load())
	}
	if socket.maxActive.Load() != 1 {
		t.Fatalf("observed %d concurrent writers", socket.maxActive.Load())
	}
}

func TestFullSendQueueClosesSlowClient(t *testing.T) {
	connection := testConnection(t, 9, "slow", newFakeSocket(), &fakeRoutes{}, 1)
	if err := connection.Enqueue([]byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := connection.Enqueue([]byte("two")); !errors.Is(err, ErrSlowClient) {
		t.Fatalf("got %v, want slow client", err)
	}
	select {
	case <-connection.Done():
	case <-time.After(time.Second):
		t.Fatal("slow connection remains open")
	}
}

type validatorStub struct {
	sender  int64
	allowed bool
	reason  string
	err     error
}

type timeoutValidator struct{}

func (timeoutValidator) ValidateSingle(ctx context.Context, _, _, _ int64) (bool, string, error) {
	<-ctx.Done()
	return false, "", ctx.Err()
}
func (timeoutValidator) ValidateGroup(ctx context.Context, _, _ int64) (bool, string, error) {
	<-ctx.Done()
	return false, "", ctx.Err()
}

func (v *validatorStub) ValidateSingle(_ context.Context, sender, _, _ int64) (bool, string, error) {
	v.sender = sender
	return v.allowed, v.reason, v.err
}
func (v *validatorStub) ValidateGroup(_ context.Context, sender, _ int64) (bool, string, error) {
	v.sender = sender
	return v.allowed, v.reason, v.err
}

type publisherStub struct {
	message CanonicalMessage
	err     error
}

func (p *publisherStub) Publish(_ context.Context, message CanonicalMessage) (CanonicalMessage, bool, error) {
	p.message = message
	return message, false, p.err
}

func TestMessageHandlerBindsSenderAndNeverFakesPublishSuccess(t *testing.T) {
	validator := &validatorStub{allowed: true}
	publisher := &publisherStub{err: ErrPublisherUnavailable}
	ids := &sequenceIDs{}
	handler, err := NewMessageHandler(validator, publisher, ids, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	connection := testConnection(t, 42, "binding", newFakeSocket(), &fakeRoutes{}, 1)
	response := handler.Handle(context.Background(), connection, []byte(`{"clientMessageId":"c1","senderId":999,"receiverId":43,"sessionId":50,"sessionType":0,"type":1,"content":"hello"}`))
	var ack Outbound
	if err = json.Unmarshal(response, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Success || ack.Code != "PUBLISHER_UNAVAILABLE" {
		t.Fatalf("unexpected ack: %#v", ack)
	}
	if validator.sender != 42 || publisher.message.SenderID != 42 {
		t.Fatalf("trusted sender was not used: validator=%d publisher=%d", validator.sender, publisher.message.SenderID)
	}
}

func TestMessageHandlerPassesExactReplyIdentityAndReturnsPermanentRejection(t *testing.T) {
	publisher := &publisherStub{err: ErrInvalidReplyTarget}
	handler, _ := NewMessageHandler(&validatorStub{allowed: true}, publisher, &sequenceIDs{}, time.Second)
	connection := testConnection(t, 42, "reply", newFakeSocket(), &fakeRoutes{}, 1)
	response := handler.Handle(context.Background(), connection, []byte(`{"clientMessageId":"reply1","receiverId":43,"sessionId":50,"sessionType":0,"type":1,"content":"hello","replyMessageId":"726913028331520155"}`))
	var ack Outbound
	if err := json.Unmarshal(response, &ack); err != nil || ack.Success || ack.Code != "INVALID_REPLY_TARGET" || publisher.message.ReplyMessageID != 726913028331520155 {
		t.Fatalf("reply=%d ack=%+v err=%v", publisher.message.ReplyMessageID, ack, err)
	}
}

func TestMessageHandlerMetricsPublishSuccessAndFailure(t *testing.T) {
	registry := prometheus.NewRegistry()
	metric, err := relaymetrics.New("relayim-realtime", registry)
	if err != nil {
		t.Fatal(err)
	}
	connection := testConnection(t, 42, "metric-message", newFakeSocket(), &fakeRoutes{}, 1)
	payload := []byte(`{"clientMessageId":"metric-1","receiverId":43,"sessionId":50,"sessionType":0,"type":1,"content":"hello"}`)
	failed, _ := NewMessageHandler(&validatorStub{allowed: true}, &publisherStub{err: errors.New("Kafka unavailable")}, &sequenceIDs{}, time.Second, metric)
	failed.Handle(context.Background(), connection, payload)
	succeeded, _ := NewMessageHandler(&validatorStub{allowed: true}, &publisherStub{}, &sequenceIDs{}, time.Second, metric)
	succeeded.Handle(context.Background(), connection, payload)
	expected := `
# HELP relayim_message_publish_total Canonical message publication attempts.
# TYPE relayim_message_publish_total counter
relayim_message_publish_total{result="failed"} 1
relayim_message_publish_total{result="success"} 1
# HELP relayim_message_received_total Inbound message frames.
# TYPE relayim_message_received_total counter
relayim_message_received_total{message_type="single",result="failed"} 1
relayim_message_received_total{message_type="single",result="success"} 1
`
	if err = testutil.GatherAndCompare(registry, bytes.NewBufferString(expected), "relayim_message_publish_total", "relayim_message_received_total"); err != nil {
		t.Fatal(err)
	}
}

func TestMessageHandlerRejectsTrailingJSONValue(t *testing.T) {
	handler, err := NewMessageHandler(&validatorStub{allowed: true}, &publisherStub{}, &sequenceIDs{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	connection := testConnection(t, 42, "trailing", newFakeSocket(), &fakeRoutes{}, 1)
	response := handler.Handle(context.Background(), connection, []byte(`{"receiverId":43,"sessionId":50,"sessionType":0,"type":1,"content":"hello"} {}`))
	var outbound Outbound
	if err = json.Unmarshal(response, &outbound); err != nil {
		t.Fatal(err)
	}
	if outbound.Success || outbound.Code != "INVALID_MESSAGE" {
		t.Fatalf("unexpected response: %#v", outbound)
	}
}

func TestMessageHandlerReturnsValidationUnavailableOnRPCTimeout(t *testing.T) {
	handler, err := NewMessageHandler(timeoutValidator{}, &publisherStub{}, &sequenceIDs{}, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	connection := testConnection(t, 42, "timeout", newFakeSocket(), &fakeRoutes{}, 1)
	response := handler.Handle(context.Background(), connection, []byte(`{"receiverId":43,"sessionId":50,"sessionType":0,"type":1,"content":"hello"}`))
	var outbound Outbound
	if err = json.Unmarshal(response, &outbound); err != nil {
		t.Fatal(err)
	}
	if outbound.Success || outbound.Code != "VALIDATION_UNAVAILABLE" {
		t.Fatalf("unexpected response: %#v", outbound)
	}
}

func TestShutdownIsIdempotentAndStopsConnection(t *testing.T) {
	connection := testConnection(t, 55, "shutdown", newFakeSocket(), &fakeRoutes{}, 1)
	manager := NewChannelManager()
	manager.Register(connection)
	done := make(chan struct{})
	go func() { connection.Run(); close(done) }()
	manager.CloseAll()
	manager.CloseAll()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("connection goroutines did not stop")
	}
}

func TestDeliveryVisibleRouteBeforeLocalReadyRemainsPending(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	manager := NewChannelManager()
	consumer, err := NewDeliveryConsumer(client, manager, DeliveryConsumerConfig{Namespace: "relayim-test", NodeID: "node-a", ConsumerName: "consumer-a", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err = consumer.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	routes, _ := NewRedisRouteStore(client, "relayim-test")
	if err = routes.Register(context.Background(), RouteLease{UserID: 7, NodeID: "node-a", ConnectionID: "initializing", SessionID: "s", ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}, time.Minute); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	messageEvent := event.NewMessage("event-1", "", "", now, event.MessagePayload{MessageID: 11, ClientMessageID: "client-1", SessionID: 12, SessionType: 0, SenderID: 8, ReceiverID: 7, MessageType: 1, Content: "hello", CreatedTime: now})
	encoded, _ := event.EncodeMessage(messageEvent)
	id, err := client.XAdd(context.Background(), &redis.XAddArgs{Stream: consumer.stream, Values: map[string]any{"messageId": 11, "userId": 7, "connectionId": "initializing", "event": string(encoded)}}).Result()
	if err != nil {
		t.Fatal(err)
	}
	streams, err := client.XReadGroup(context.Background(), &redis.XReadGroupArgs{Group: DeliveryConsumerGroup, Consumer: "consumer-a", Streams: []string{consumer.stream, ">"}, Count: 1}).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err = consumer.process(context.Background(), streams[0].Messages[0]); err != nil {
		t.Fatal(err)
	}
	pending := client.XPending(context.Background(), consumer.stream, DeliveryConsumerGroup).Val()
	if pending.Count != 1 || client.XLen(context.Background(), consumer.stream).Val() != 1 {
		t.Fatalf("initializing delivery was acknowledged: id=%s pending=%+v", id, pending)
	}
}

func TestDeliveryAcknowledgementAtomicallyRemovesPendingAndEntry(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	consumer, _ := NewDeliveryConsumer(client, NewChannelManager(), DeliveryConsumerConfig{Namespace: "atomic-test", NodeID: "node-a", ConsumerName: "test", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 10, MaxDeliveries: 3})
	ctx := context.Background()
	if err := consumer.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	id := client.XAdd(ctx, &redis.XAddArgs{Stream: consumer.stream, Values: map[string]any{"test": "entry"}}).Val()
	if _, err := client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: DeliveryConsumerGroup, Consumer: "test", Streams: []string{consumer.stream, ">"}, Count: 1}).Result(); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := consumer.ack(cancelled, id); err == nil {
		t.Fatal("cancelled ACK succeeded")
	}
	if client.XPending(ctx, consumer.stream, DeliveryConsumerGroup).Val().Count != 1 || client.XLen(ctx, consumer.stream).Val() != 1 {
		t.Fatal("failed operation lost pending entry")
	}
	if err := consumer.ack(ctx, id); err != nil {
		t.Fatal(err)
	}
	if client.XPending(ctx, consumer.stream, DeliveryConsumerGroup).Val().Count != 0 || client.XLen(ctx, consumer.stream).Val() != 0 {
		t.Fatal("pending or entry retained after ACK")
	}
	if err := consumer.ack(ctx, id); err != nil {
		t.Fatalf("ACK replay not idempotent: %v", err)
	}
}

func TestMessageHandlerCanonicalizesTimestampBeforePublishing(t *testing.T) {
	publisher := &publisherStub{}
	handler, _ := NewMessageHandler(&validatorStub{allowed: true}, publisher, &sequenceIDs{}, time.Second)
	handler.now = func() time.Time { return time.Date(2026, 11, 16, 0, 0, 0, 123800000, time.UTC) }
	connection := testConnection(t, 42, "precision", newFakeSocket(), &fakeRoutes{}, 1)
	response := handler.Handle(context.Background(), connection, []byte(`{"clientMessageId":"precision","receiverId":43,"sessionId":50,"sessionType":0,"type":1,"content":"hello"}`))
	var ack Outbound
	if err := json.Unmarshal(response, &ack); err != nil {
		t.Fatal(err)
	}
	if !ack.Success || publisher.message.CreatedTime.Nanosecond() != 124000000 {
		t.Fatalf("ack=%s published=%v", response, publisher.message.CreatedTime)
	}
}

func TestHandshakeAuthOriginAndRevocation(t *testing.T) {
	config := validConfig()
	managerTokens, err := auth.NewManager(config.JWT)
	if err != nil {
		t.Fatal(err)
	}
	store := auth.NewMemoryStore()
	authenticator, _ := NewAuthenticator(managerTokens, store, false)
	manager := NewChannelManager()
	routes := &fakeRoutes{manager: manager, registered: make(chan struct{}, 1)}
	messageHandler, _ := NewMessageHandler(&validatorStub{allowed: true}, UnavailablePublisher{}, &sequenceIDs{}, time.Second)
	server, err := NewServer(config, authenticator, manager, routes, messageHandler, &sequenceIDs{})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + "/ws/chat?userId=999"
	if _, response, _ := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"https://relayim.example"}}); response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status: %v", response)
	}
	badTokenHeader := http.Header{"Origin": []string{"https://relayim.example"}, "Authorization": []string{"Bearer invalid.token.value"}}
	if _, response, _ := websocket.DefaultDialer.Dial(wsURL, badTokenHeader); response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token status: %v", response)
	}
	pair, err := managerTokens.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(context.Background(), pair.Session, time.Minute, time.Hour, true); err != nil {
		t.Fatal(err)
	}
	headers := http.Header{"Origin": []string{"https://evil.example"}, "Authorization": []string{"Bearer " + pair.AccessToken}}
	if _, response, _ := websocket.DefaultDialer.Dial(wsURL, headers); response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin status: %v", response)
	}
	headers.Set("Origin", "https://relayim.example")
	connection, response, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("valid handshake response=%v err=%v", response, err)
	}
	// Dial returns once HTTP Upgrade is flushed, before the handler necessarily
	// registers its lease. Wait for that attempt, then assert the same ordering.
	select {
	case <-routes.registered:
	case <-time.After(time.Second):
		t.Fatal("route registration did not finish after upgrade")
	}
	if !routes.observedLocal() {
		t.Fatal("Redis route became visible before local ChannelManager registration")
	}
	_ = connection.Close()
	routes.setFailure(errors.New("Redis unavailable"))
	failed, response, dialErr := websocket.DefaultDialer.Dial(wsURL, headers)
	if dialErr != nil {
		t.Fatalf("route failure occurs after upgrade: response=%v err=%v", response, dialErr)
	}
	_ = failed.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err = failed.ReadMessage(); err == nil {
		t.Fatal("route registration failure left upgraded socket usable")
	}
	if manager.Count() != 0 {
		t.Fatal("route registration failure left local connection registered")
	}
	routes.setFailure(nil)
	if err = store.Revoke(context.Background(), 42, pair.Session.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, response, _ = websocket.DefaultDialer.Dial(wsURL, headers); response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token status: %v", response)
	}
}

func validConfig() Config {
	return Config{ListenAddr: "127.0.0.1:8083", AdvertiseAddr: "127.0.0.1:8083", PublicWSURL: "ws://127.0.0.1:8083/ws/chat", NodeID: "node-a", AllowedOrigins: []string{"https://relayim.example"}, RedisAddr: "127.0.0.1:6379", RedisNamespace: "relayim-test", EtcdEndpoints: []string{"127.0.0.1:2379"}, UserRPCAddr: "127.0.0.1:8082", KafkaBrokers: []string{"127.0.0.1:9092"}, JWT: auth.TokenConfig{Issuer: "relayim", Audience: "clients", SigningKey: strings.Repeat("s", 32), AccessTTL: time.Minute, RefreshTTL: time.Hour, ClockSkew: time.Second, TokenPrefix: "Bearer", TokenSource: "header"}, Snowflake: idgen.Config{WorkerID: 0, DataCenterID: 0}, SendQueueSize: 8, WriteWait: time.Second, PongWait: 4 * time.Second, PingPeriod: 2 * time.Second, LeaseTTL: 8 * time.Second, LeaseRenew: 3 * time.Second, RPCTimeout: time.Second, PublishTimeout: time.Second, MessageDedupeTTL: time.Hour, PublishLockTTL: 3 * time.Second, DeliveryReadBlock: 100 * time.Millisecond, DeliveryClaimIdle: time.Second, DeliveryConsumerName: "node-a-test", DeliveryBatchSize: 100, DeliveryMaxAttempts: 5, MaxMessageBytes: 1024, ShutdownTimeout: time.Second}
}
