package metrics

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

var durationBuckets = []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2, 5}

// Metrics owns one process registry. Constructors reuse already registered
// collectors, so tests can safely create multiple wrappers around one registry.
type Metrics struct {
	service string
	gather  prometheus.Gatherer

	httpRequests *prometheus.CounterVec
	httpDuration *prometheus.HistogramVec
	rpcRequests  *prometheus.CounterVec
	rpcDuration  *prometheus.HistogramVec

	websocketConnections *prometheus.GaugeVec
	websocketConnect     *prometheus.CounterVec
	websocketDisconnect  *prometheus.CounterVec
	websocketQueueFull   *prometheus.CounterVec

	messageReceived         *prometheus.CounterVec
	messagePublish          *prometheus.CounterVec
	messagePublishDuration  *prometheus.HistogramVec
	messageStore            *prometheus.CounterVec
	messageRoute            *prometheus.CounterVec
	messageDelivery         *prometheus.CounterVec
	messageDeliveryDuration *prometheus.HistogramVec

	kafkaConsumer     *prometheus.CounterVec
	streamPending     *prometheus.GaugeVec
	streamClaim       *prometheus.CounterVec
	offlinePull       *prometheus.CounterVec
	offlinePullCount  *prometheus.HistogramVec
	offlineACK        *prometheus.CounterVec
	offlineDuration   *prometheus.HistogramVec
	outboxEvents      *prometheus.GaugeVec
	outboxPublish     *prometheus.CounterVec
	deadLetters       *prometheus.GaugeVec
	deadLetterTotal   *prometheus.CounterVec
	redpacketCreate   *prometheus.CounterVec
	redpacketClaim    *prometheus.CounterVec
	redpacketSettle   *prometheus.CounterVec
	redpacketRefund   *prometheus.CounterVec
	redpacketReplay   *prometheus.CounterVec
	canalEvents       *prometheus.CounterVec
	canalLastEvent    *prometheus.GaugeVec
	identityDuration  *prometheus.HistogramVec
	identityInventory *prometheus.GaugeVec
	identityCleanup   *prometheus.CounterVec
}

func New(service string, registry *prometheus.Registry) (*Metrics, error) {
	if strings.TrimSpace(service) == "" || registry == nil {
		return nil, errors.New("metrics service and registry are required")
	}
	m := &Metrics{service: service, gather: registry}
	var err error
	if err = registerRuntime(registry); err != nil {
		return nil, err
	}
	if m.identityDuration, err = histogram(registry, "relayim_message_identity_duration_seconds", "Durable message identity reservation duration.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.identityInventory, err = gauge(registry, "relayim_message_identity_inventory", "Reservation rows, payload bytes and oldest age.", []string{"measure"}); err != nil {
		return nil, err
	}
	if m.identityCleanup, err = counter(registry, "relayim_message_identity_cleanup_total", "Reservation cleanup rows and failures.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.httpRequests, err = counter(registry, "relayim_http_requests_total", "HTTP requests by bounded operation and result.", []string{"service", "operation", "result"}); err != nil {
		return nil, err
	}
	if m.httpDuration, err = histogram(registry, "relayim_http_request_duration_seconds", "HTTP request duration in seconds.", []string{"service", "operation", "result"}); err != nil {
		return nil, err
	}
	if m.rpcRequests, err = counter(registry, "relayim_rpc_requests_total", "RPC requests by operation and result.", []string{"service", "operation", "result"}); err != nil {
		return nil, err
	}
	if m.rpcDuration, err = histogram(registry, "relayim_rpc_request_duration_seconds", "RPC request duration in seconds.", []string{"service", "operation", "result"}); err != nil {
		return nil, err
	}
	if m.websocketConnections, err = gauge(registry, "relayim_websocket_connections", "Current registered WebSocket connections.", []string{"node"}); err != nil {
		return nil, err
	}
	if m.websocketConnect, err = counter(registry, "relayim_websocket_connect_total", "WebSocket connection attempts.", []string{"node", "result"}); err != nil {
		return nil, err
	}
	if m.websocketDisconnect, err = counter(registry, "relayim_websocket_disconnect_total", "WebSocket disconnects by bounded reason.", []string{"node", "reason"}); err != nil {
		return nil, err
	}
	if m.websocketQueueFull, err = counter(registry, "relayim_websocket_send_queue_full_total", "WebSocket send queue full events.", []string{"node"}); err != nil {
		return nil, err
	}
	if m.messageReceived, err = counter(registry, "relayim_message_received_total", "Inbound message frames.", []string{"message_type", "result"}); err != nil {
		return nil, err
	}
	if m.messagePublish, err = counter(registry, "relayim_message_publish_total", "Canonical message publication attempts.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.messagePublishDuration, err = histogram(registry, "relayim_message_publish_duration_seconds", "Canonical message publication duration in seconds.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.messageStore, err = counter(registry, "relayim_message_store_total", "Canonical message storage outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.messageRoute, err = counter(registry, "relayim_message_route_total", "Canonical message routing outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.messageDelivery, err = counter(registry, "relayim_message_delivery_total", "Realtime node delivery outcomes.", []string{"node", "result"}); err != nil {
		return nil, err
	}
	if m.messageDeliveryDuration, err = histogram(registry, "relayim_message_delivery_duration_seconds", "Redis Stream consume-to-client-queue duration in seconds.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.kafkaConsumer, err = counter(registry, "relayim_kafka_consumer_total", "Kafka consumer outcomes.", []string{"consumer", "result"}); err != nil {
		return nil, err
	}
	if m.streamPending, err = gauge(registry, "relayim_redis_stream_pending", "Actual Redis Stream consumer-group pending count.", []string{"stream", "group"}); err != nil {
		return nil, err
	}
	if m.streamClaim, err = counter(registry, "relayim_redis_stream_claim_total", "Redis Stream pending recovery outcomes.", []string{"stream", "result"}); err != nil {
		return nil, err
	}
	if m.offlinePull, err = counter(registry, "relayim_offline_pull_total", "Offline pull outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.offlinePullCount, err = histogram(registry, "relayim_offline_pull_messages", "Messages returned per Offline pull.", nil, prometheus.ExponentialBuckets(1, 2, 9)...); err != nil {
		return nil, err
	}
	if m.offlineACK, err = counter(registry, "relayim_offline_ack_total", "Offline ACK outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.offlineDuration, err = histogram(registry, "relayim_offline_pull_duration_seconds", "Offline pull duration in seconds.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.outboxEvents, err = gauge(registry, "relayim_outbox_events", "Current durable Outbox rows by status.", []string{"event_type", "status"}); err != nil {
		return nil, err
	}
	if m.outboxPublish, err = counter(registry, "relayim_outbox_publish_total", "Outbox publication outcomes.", []string{"event_type", "result"}); err != nil {
		return nil, err
	}
	if m.deadLetters, err = gauge(registry, "relayim_dead_letter_events", "Current durable dead-letter rows.", []string{"event_type", "status"}); err != nil {
		return nil, err
	}
	if m.deadLetterTotal, err = counter(registry, "relayim_dead_letter_total", "Dead letters created during this process run.", []string{"event_type", "reason"}); err != nil {
		return nil, err
	}
	if m.redpacketCreate, err = counter(registry, "relayim_redpacket_create_total", "RedPacket creation outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.redpacketClaim, err = counter(registry, "relayim_redpacket_claim_total", "RedPacket claim outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.redpacketSettle, err = counter(registry, "relayim_redpacket_settlement_total", "RedPacket settlement outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.redpacketRefund, err = counter(registry, "relayim_redpacket_refund_total", "RedPacket refund outcomes.", []string{"result"}); err != nil {
		return nil, err
	}
	if m.redpacketReplay, err = counter(registry, "relayim_redpacket_replay_total", "RedPacket replay outcomes.", []string{"event_type", "result"}); err != nil {
		return nil, err
	}
	if m.canalEvents, err = counter(registry, "relayim_canal_events_total", "Canal events by allowlisted table and operation.", []string{"table", "operation", "result"}); err != nil {
		return nil, err
	}
	if m.canalLastEvent, err = gauge(registry, "relayim_canal_last_event_timestamp_seconds", "Unix timestamp of the last successfully projected Canal event.", []string{"table"}); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Metrics) ObserveIdentityReservation(success bool, elapsed time.Duration) {
	result := "failed"
	if success {
		result = "success"
	}
	m.identityDuration.WithLabelValues(result).Observe(elapsed.Seconds())
}

func (m *Metrics) ObserveIdentityInventory(rows, bytes int64, oldestSeconds float64) {
	m.identityInventory.WithLabelValues("rows").Set(float64(rows))
	m.identityInventory.WithLabelValues("payload_bytes").Set(float64(bytes))
	m.identityInventory.WithLabelValues("oldest_seconds").Set(oldestSeconds)
}

func (m *Metrics) IdentityCleanup(rows int64, failed bool) {
	m.identityCleanup.WithLabelValues("removed").Add(float64(rows))
	if failed {
		m.identityCleanup.WithLabelValues("failed").Inc()
	}
}

func NewRegistry(service string) (*Metrics, error) { return New(service, prometheus.NewRegistry()) }
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.gather, promhttp.HandlerOpts{EnableOpenMetrics: true})
}

func (m *Metrics) HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		result := "success"
		if recorder.status >= 400 {
			result = "error"
		}
		op := boundedHTTPOperation(r)
		m.httpRequests.WithLabelValues(m.service, op, result).Inc()
		m.httpDuration.WithLabelValues(m.service, op, result).Observe(time.Since(start).Seconds())
	})
}

func (m *Metrics) UnaryServerInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()
	response, err := handler(ctx, req)
	result := "success"
	if err != nil {
		result = status.Code(err).String()
	}
	op := "rpc"
	if info != nil {
		parts := strings.Split(strings.Trim(info.FullMethod, "/"), "/")
		op = parts[len(parts)-1]
	}
	m.rpcRequests.WithLabelValues(m.service, op, result).Inc()
	m.rpcDuration.WithLabelValues(m.service, op, result).Observe(time.Since(start).Seconds())
	return response, err
}

func (m *Metrics) WebSocketRegistered(node string, replacement bool) {
	if !replacement {
		m.websocketConnections.WithLabelValues(node).Inc()
	}
}
func (m *Metrics) WebSocketRollback(node string) { m.websocketConnections.WithLabelValues(node).Dec() }
func (m *Metrics) WebSocketDisconnectOnly(node, reason string) {
	m.websocketDisconnect.WithLabelValues(node, disconnectReason(reason)).Inc()
}
func (m *Metrics) WebSocketRemoved(node, reason string) {
	m.websocketConnections.WithLabelValues(node).Dec()
	m.websocketDisconnect.WithLabelValues(node, disconnectReason(reason)).Inc()
}
func (m *Metrics) WebSocketConnect(node, result string) {
	m.websocketConnect.WithLabelValues(node, binaryResult(result)).Inc()
}
func (m *Metrics) WebSocketQueueFull(node string) { m.websocketQueueFull.WithLabelValues(node).Inc() }
func (m *Metrics) MessageReceived(kind, result string) {
	m.messageReceived.WithLabelValues(messageType(kind), resultValue(result)).Inc()
}
func (m *Metrics) ObservePublish(result string, elapsed time.Duration) {
	result = binaryResult(result)
	m.messagePublish.WithLabelValues(result).Inc()
	m.messagePublishDuration.WithLabelValues(result).Observe(elapsed.Seconds())
}
func (m *Metrics) MessageStore(result string) {
	m.messageStore.WithLabelValues(resultValue(result)).Inc()
}
func (m *Metrics) MessageRoute(result string) {
	m.messageRoute.WithLabelValues(resultValue(result)).Inc()
}
func (m *Metrics) ObserveDelivery(node, result string, elapsed time.Duration) {
	m.messageDelivery.WithLabelValues(node, deliveryResult(result)).Inc()
	m.messageDeliveryDuration.WithLabelValues(deliveryResult(result)).Observe(elapsed.Seconds())
}
func (m *Metrics) KafkaConsumer(consumer, result string) {
	m.kafkaConsumer.WithLabelValues(consumer, consumerResult(result)).Inc()
}
func (m *Metrics) SetStreamPending(stream, group string, value float64) {
	m.streamPending.WithLabelValues(stream, group).Set(value)
}
func (m *Metrics) StreamClaim(stream, result string) {
	m.streamClaim.WithLabelValues(stream, claimResult(result)).Inc()
}
func (m *Metrics) ObserveOfflinePull(result string, count int, elapsed time.Duration) {
	result = resultValue(result)
	m.offlinePull.WithLabelValues(result).Inc()
	m.offlineDuration.WithLabelValues(result).Observe(elapsed.Seconds())
	if result == "success" {
		m.offlinePullCount.WithLabelValues().Observe(float64(count))
	}
}
func (m *Metrics) OfflineACK(result string) { m.offlineACK.WithLabelValues(resultValue(result)).Inc() }
func (m *Metrics) SetOutbox(eventType, status string, value float64) {
	m.outboxEvents.WithLabelValues(eventType, status).Set(value)
}
func (m *Metrics) OutboxPublish(eventType, result string) {
	m.outboxPublish.WithLabelValues(eventType, resultValue(result)).Inc()
}
func (m *Metrics) SetDeadLetters(eventType string, value float64) {
	m.deadLetters.WithLabelValues(eventType, "durable").Set(value)
}
func (m *Metrics) DeadLetter(eventType, reason string) {
	m.deadLetterTotal.WithLabelValues(eventType, safeReason(reason)).Inc()
}
func (m *Metrics) RedPacketCreate(result string) {
	m.redpacketCreate.WithLabelValues(resultValue(result)).Inc()
}
func (m *Metrics) RedPacketClaim(result string) {
	m.redpacketClaim.WithLabelValues(redpacketClaimResult(result)).Inc()
}
func (m *Metrics) RedPacketSettlement(result string) {
	m.redpacketSettle.WithLabelValues(resultValue(result)).Inc()
}
func (m *Metrics) RedPacketRefund(result string) {
	m.redpacketRefund.WithLabelValues(resultValue(result)).Inc()
}
func (m *Metrics) RedPacketReplay(eventType, result string) {
	m.redpacketReplay.WithLabelValues(eventType, resultValue(result)).Inc()
}
func (m *Metrics) CanalEvent(table, operation, result string, occurred time.Time) {
	table = canalTable(table)
	m.canalEvents.WithLabelValues(table, operationValue(operation), resultValue(result)).Inc()
	if resultValue(result) == "success" {
		stamp := occurred
		if stamp.IsZero() {
			stamp = time.Now()
		}
		m.canalLastEvent.WithLabelValues(table).Set(float64(stamp.UTC().Unix()))
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("HTTP response writer does not support hijacking")
	}
	return hijacker.Hijack()
}
func (w *statusRecorder) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusRecorder) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }
func boundedHTTPOperation(r *http.Request) string {
	p := strings.Trim(r.URL.Path, "/")
	if p == "" {
		return "root"
	}
	first := strings.Split(p, "/")[0]
	switch first {
	case "healthz", "readyz", "metrics":
		return first
	case "ws":
		return "ws_chat"
	case "api":
		return "api"
	default:
		return "other"
	}
}

func registerRuntime(reg prometheus.Registerer) error {
	for _, c := range []prometheus.Collector{collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{})} {
		if err := reg.Register(c); err != nil {
			if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
				return err
			}
		}
	}
	return nil
}
func counter(reg prometheus.Registerer, name, help string, labels []string) (*prometheus.CounterVec, error) {
	return register(reg, prometheus.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels))
}
func gauge(reg prometheus.Registerer, name, help string, labels []string) (*prometheus.GaugeVec, error) {
	return register(reg, prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help}, labels))
}
func histogram(reg prometheus.Registerer, name, help string, labels []string, custom ...float64) (*prometheus.HistogramVec, error) {
	buckets := durationBuckets
	if len(custom) > 0 {
		buckets = custom
	}
	return register(reg, prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: name, Help: help, Buckets: buckets}, labels))
}
func register[T prometheus.Collector](reg prometheus.Registerer, collector T) (T, error) {
	if err := reg.Register(collector); err != nil {
		var already prometheus.AlreadyRegisteredError
		if errors.As(err, &already) {
			if existing, ok := already.ExistingCollector.(T); ok {
				return existing, nil
			}
		}
		var zero T
		return zero, err
	}
	return collector, nil
}

func binaryResult(v string) string {
	if v == "success" {
		return "success"
	}
	return "failed"
}
func resultValue(v string) string {
	switch v {
	case "success", "failed", "retry", "dlq", "duplicate", "not_found":
		return v
	}
	return "failed"
}
func messageType(v string) string {
	if v == "single" || v == "group" {
		return v
	}
	return "unknown"
}
func deliveryResult(v string) string {
	switch v {
	case "success", "offline", "failed", "pending":
		return v
	}
	return "failed"
}
func consumerResult(v string) string {
	switch v {
	case "success", "retry", "failed", "dlq":
		return v
	}
	return "failed"
}
func claimResult(v string) string {
	switch v {
	case "success", "empty", "failed":
		return v
	}
	return "failed"
}
func redpacketClaimResult(v string) string {
	switch v {
	case "success", "duplicate", "empty", "expired", "failed":
		return v
	}
	return "failed"
}
func disconnectReason(v string) string {
	switch v {
	case "client_close", "heartbeat_timeout", "write_timeout", "slow_client", "replaced", "route_lost", "auth_revoked", "server_shutdown", "internal":
		return v
	}
	return "internal"
}
func safeReason(v string) string {
	switch v {
	case "timeout", "unauthorized", "rate_limited", "publish_failed", "database_failed", "redis_failed", "kafka_failed", "slow_client", "invalid_payload", "identity_conflict", "not_found", "internal":
		return v
	}
	return "internal"
}
func canalTable(v string) string {
	if v == "message" {
		return v
	}
	return "other"
}
func operationValue(v string) string {
	switch strings.ToLower(v) {
	case "insert", "update", "delete":
		return strings.ToLower(v)
	}
	return "other"
}
