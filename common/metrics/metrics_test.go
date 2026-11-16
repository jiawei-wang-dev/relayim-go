package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestRegistryReuseDoesNotPanic(t *testing.T) {
	registry := prometheus.NewRegistry()
	first, err := New("relayim-test", registry)
	if err != nil {
		t.Fatal(err)
	}
	second, err := New("relayim-test", registry)
	if err != nil {
		t.Fatal(err)
	}
	first.ObservePublish("success", time.Millisecond)
	second.ObservePublish("failed", 2*time.Millisecond)
	if got := testutil.ToFloat64(first.messagePublish.WithLabelValues("success")); got != 1 {
		t.Fatalf("success counter=%v", got)
	}
}

func TestMetricsUseOnlyBoundedLabels(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics, err := New("relayim-test", registry)
	if err != nil {
		t.Fatal(err)
	}
	metrics.MessageReceived("single", "success")
	metrics.RedPacketClaim("duplicate")
	metrics.DeadLetter("relayim.message.accepted", "raw database error")
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		for _, metric := range family.Metric {
			for _, label := range metric.Label {
				name := label.GetName()
				for _, forbidden := range []string{"user_id", "session_id", "message_id", "client_message_id", "trace_id", "connection_id", "red_packet_id", "claim_id", "token"} {
					if name == forbidden {
						t.Fatalf("forbidden label %q in %s", name, family.GetName())
					}
				}
			}
		}
	}
}

func TestHandlerAndHTTPMiddleware(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics, _ := New("relayim-test", registry)
	handler := metrics.HTTPMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	req := httptest.NewRequest(http.MethodGet, "/api/user/7", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if got := testutil.ToFloat64(metrics.httpRequests.WithLabelValues("relayim-test", "api", "success")); got != 1 {
		t.Fatalf("HTTP counter=%v", got)
	}
	metricsResponse := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(metricsResponse, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if metricsResponse.Code != http.StatusOK || !strings.Contains(metricsResponse.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("metrics response=%d %q", metricsResponse.Code, metricsResponse.Header().Get("Content-Type"))
	}
}

func TestBusinessMetricWrappers(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics, _ := New("relayim-test", registry)
	metrics.WebSocketRegistered("node-a", false)
	metrics.WebSocketRegistered("node-a", true)
	if got := testutil.ToFloat64(metrics.websocketConnections.WithLabelValues("node-a")); got != 1 {
		t.Fatalf("connections=%v", got)
	}
	metrics.WebSocketRemoved("node-a", "replaced")
	if got := testutil.ToFloat64(metrics.websocketConnections.WithLabelValues("node-a")); got != 0 {
		t.Fatalf("connections=%v", got)
	}
	metrics.ObserveDelivery("node-a", "success", time.Millisecond)
	metrics.ObserveOfflinePull("success", 3, time.Millisecond)
	metrics.OfflineACK("success")
	metrics.RedPacketClaim("duplicate")
	metrics.RedPacketRefund("success")
	metrics.RedPacketReplay("claim", "success")
	for name, value := range map[string]float64{"delivery": testutil.ToFloat64(metrics.messageDelivery.WithLabelValues("node-a", "success")), "offline": testutil.ToFloat64(metrics.offlinePull.WithLabelValues("success")), "ack": testutil.ToFloat64(metrics.offlineACK.WithLabelValues("success")), "claim": testutil.ToFloat64(metrics.redpacketClaim.WithLabelValues("duplicate")), "refund": testutil.ToFloat64(metrics.redpacketRefund.WithLabelValues("success")), "replay": testutil.ToFloat64(metrics.redpacketReplay.WithLabelValues("claim", "success"))} {
		if value != 1 {
			t.Fatalf("%s=%v", name, value)
		}
	}
}

func TestIdentityMetricsReportReservationAndCleanup(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics, err := New("user-rpc", registry)
	if err != nil {
		t.Fatal(err)
	}
	metrics.ObserveIdentityReservation(true, time.Millisecond)
	metrics.ObserveIdentityReservation(false, 2*time.Millisecond)
	metrics.ObserveIdentityInventory(2, 1024, 60)
	metrics.IdentityCleanup(3, true)
	if got := testutil.ToFloat64(metrics.identityInventory.WithLabelValues("rows")); got != 2 {
		t.Fatalf("rows=%v", got)
	}
	if got := testutil.ToFloat64(metrics.identityInventory.WithLabelValues("payload_bytes")); got != 1024 {
		t.Fatalf("bytes=%v", got)
	}
	if got := testutil.ToFloat64(metrics.identityCleanup.WithLabelValues("removed")); got != 3 {
		t.Fatalf("removed=%v", got)
	}
	if got := testutil.ToFloat64(metrics.identityCleanup.WithLabelValues("failed")); got != 1 {
		t.Fatalf("failures=%v", got)
	}
}
