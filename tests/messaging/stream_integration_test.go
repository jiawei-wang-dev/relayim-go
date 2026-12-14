package messaging_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/realtime"
	redis "github.com/redis/go-redis/v9"
)

type integrationSocket struct {
	closed chan struct{}
	writes chan []byte
	once   sync.Once
}

func newIntegrationSocket() *integrationSocket {
	return &integrationSocket{closed: make(chan struct{}), writes: make(chan []byte, 10)}
}
func (s *integrationSocket) ReadMessage() (int, []byte, error) {
	<-s.closed
	return 0, nil, errors.New("closed")
}
func (s *integrationSocket) WriteMessage(messageType int, payload []byte) error {
	if messageType == websocket.TextMessage {
		s.writes <- append([]byte(nil), payload...)
	}
	return nil
}
func (*integrationSocket) SetReadLimit(int64)                {}
func (*integrationSocket) SetReadDeadline(time.Time) error   { return nil }
func (*integrationSocket) SetWriteDeadline(time.Time) error  { return nil }
func (*integrationSocket) SetPongHandler(func(string) error) {}
func (s *integrationSocket) Close() error                    { s.once.Do(func() { close(s.closed) }); return nil }

type integrationRoutes struct{}

func (integrationRoutes) Register(context.Context, realtime.RouteLease, time.Duration) error {
	return nil
}
func (integrationRoutes) Owned(context.Context, int64, string) (bool, error) { return true, nil }
func (integrationRoutes) Renew(context.Context, int64, string, int64, time.Duration) error {
	return nil
}
func (integrationRoutes) Delete(context.Context, int64, string) error { return nil }

type integrationFrames struct{}

func (integrationFrames) Handle(context.Context, *realtime.Connection, []byte) []byte { return nil }

func TestPhase6PendingIsRecoveredByXAUTOCLAIM(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_PHASE6") == "" {
		t.Skip("phase-6 integration environment is not set")
	}
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("RELAYIM_REDIS_ADDR"), Password: os.Getenv("RELAYIM_REDIS_PASSWORD")})
	defer client.Close()
	namespace := os.Getenv("RELAYIM_REDIS_NAMESPACE") + "-claim"
	nodeID, userID, connectionID := "node-claim", int64(90901), "claim-connection"
	stream := namespace + ":realtime:deliver:" + nodeID
	_ = client.Del(context.Background(), stream).Err()

	manager := realtime.NewChannelManager()
	blocked, _ := realtime.NewConnection(context.Background(), realtime.ConnectionOptions{UserID: userID, SessionID: "session", ConnectionID: connectionID, NodeID: nodeID, Socket: newIntegrationSocket(), Routes: integrationRoutes{}, Handler: integrationFrames{}, SendQueueSize: 1, WriteWait: time.Second, PongWait: time.Hour, PingPeriod: time.Hour / 2, LeaseTTL: 2 * time.Hour, LeaseRenew: time.Hour, MaxMessageBytes: 65536})
	if err := blocked.Enqueue([]byte("already-full")); err != nil {
		t.Fatal(err)
	}
	manager.Register(blocked)
	eventBytes, _ := event.EncodeMessage(event.NewMessage("claim-event", "", "", time.Now().UTC(), event.MessagePayload{MessageID: 91901, ClientMessageID: "claim-client", SessionID: 92901, SessionType: 0, SenderID: 93901, ReceiverID: userID, MessageType: 1, Content: "recover", CreatedTime: time.Now().UTC()}))
	client.XAdd(context.Background(), &redis.XAddArgs{Stream: stream, Values: map[string]any{"messageId": 91901, "userId": userID, "connectionId": connectionID, "event": string(eventBytes)}})
	config := realtime.DeliveryConsumerConfig{Namespace: namespace, NodeID: nodeID, ConsumerName: "crashed", ReadBlock: 50 * time.Millisecond, ClaimIdle: 300 * time.Millisecond, BatchSize: 10, MaxDeliveries: 5}
	consumer1, _ := realtime.NewDeliveryConsumer(client, manager, config)
	ctx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan error, 1)
	go func() { done1 <- consumer1.Run(ctx1) }()
	waitPending(t, client, stream, 1)
	cancel1()
	<-done1

	socket := newIntegrationSocket()
	recovered, _ := realtime.NewConnection(context.Background(), realtime.ConnectionOptions{UserID: userID, SessionID: "session", ConnectionID: connectionID, NodeID: nodeID, Socket: socket, Routes: integrationRoutes{}, Handler: integrationFrames{}, SendQueueSize: 8, WriteWait: time.Second, PongWait: time.Hour, PingPeriod: time.Hour / 2, LeaseTTL: 2 * time.Hour, LeaseRenew: time.Hour, MaxMessageBytes: 65536})
	manager.Register(recovered)
	connectionDone := make(chan struct{})
	go func() { recovered.Run(); close(connectionDone) }()
	time.Sleep(350 * time.Millisecond)
	config.ConsumerName = "restarted"
	consumer2, _ := realtime.NewDeliveryConsumer(client, manager, config)
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- consumer2.Run(ctx2) }()
	select {
	case delivered := <-socket.writes:
		decoded, err := event.DecodeMessage(delivered)
		if err != nil || decoded.Payload.MessageID != 91901 {
			t.Fatalf("reclaimed delivery=%s err=%v", delivered, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending delivery was not reclaimed")
	}
	waitPending(t, client, stream, 0)
	if length, err := client.XLen(context.Background(), stream).Result(); err != nil || length != 0 {
		t.Fatalf("ACK must remove stream entry atomically: length=%d err=%v", length, err)
	}
	cancel2()
	<-done2
	recovered.Close()
	<-connectionDone
}

func waitPending(t *testing.T, client *redis.Client, stream string, expected int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pending, err := client.XPending(context.Background(), stream, realtime.DeliveryConsumerGroup).Result()
		if err == nil && pending.Count == expected {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("pending count did not reach %d", expected)
}

func TestPhase6ClaimScansPastFreshPendingPrefix(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_PHASE6") == "" {
		t.Skip("phase-6 integration environment is not set")
	}
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("RELAYIM_REDIS_ADDR"), Password: os.Getenv("RELAYIM_REDIS_PASSWORD")})
	defer client.Close()
	namespace := os.Getenv("RELAYIM_REDIS_NAMESPACE") + "-empty-page-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	consumer, err := realtime.NewDeliveryConsumer(client, realtime.NewChannelManager(), realtime.DeliveryConsumerConfig{Namespace: namespace, NodeID: "empty-page", ConsumerName: "recover", ReadBlock: 50 * time.Millisecond, ClaimIdle: 500 * time.Millisecond, BatchSize: 1, MaxDeliveries: 3})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := consumer.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	stream := consumer.StreamName()
	defer client.Del(context.Background(), stream)
	ids := make([]string, 21)
	for i := range ids {
		payload, err := event.EncodeMessage(event.NewMessage("scan-event", "", "", time.Now(), event.MessagePayload{MessageID: int64(99000 + i), ClientMessageID: "scan", SessionID: 99100, SenderID: 3, ReceiverID: 2, MessageType: 1, Content: "scan", CreatedTime: time.Now()}))
		if err != nil {
			t.Fatal(err)
		}
		ids[i], err = client.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"messageId": 99000 + i, "userId": 2, "connectionId": "obsolete", "event": string(payload)}}).Result()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: realtime.DeliveryConsumerGroup, Consumer: "prior", Streams: []string{stream, ">"}, Count: 21}).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	refresh := func() error {
		return client.XClaim(ctx, &redis.XClaimArgs{Stream: stream, Group: realtime.DeliveryConsumerGroup, Consumer: "busy", Messages: ids[:20]}).Err()
	}
	if err := refresh(); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	refreshed := make(chan struct{})
	refreshErrors := make(chan error, 1)
	go func() {
		defer close(refreshed)
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if err := refresh(); err != nil {
					refreshErrors <- err
					return
				}
			}
		}
	}()
	defer func() { close(stop); <-refreshed }()
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- consumer.Run(runCtx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("consumer: %v", err)
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pending, err := client.XPendingExt(ctx, &redis.XPendingExtArgs{Stream: stream, Group: realtime.DeliveryConsumerGroup, Start: ids[20], End: ids[20], Count: 1}).Result()
		if err != nil {
			t.Fatal(err)
		}
		if len(pending) == 0 {
			select {
			case err := <-refreshErrors:
				t.Fatal(err)
			default:
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("old pending entry behind continually fresh prefix was not reclaimed")
}
