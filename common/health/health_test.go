package health_test

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/relayim-go/common/health"
)

func TestReadinessDoesNotExposeDependencyError(t *testing.T) {
	handler := health.ReadinessHandler(map[string]health.Checker{
		"mysql": func(context.Context) error { return errors.New("password=must-not-leak") },
	}, time.Second)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected status: %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "must-not-leak") {
		t.Fatal("readiness response leaked a dependency error")
	}
}

func TestReadinessGatePreservesLivenessAndOriginalReadiness(t *testing.T) {
	calls := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusTeapot)
		} else {
			w.WriteHeader(http.StatusOK)
		}
	})
	gate := health.GateReadiness(next, map[string]health.Checker{"redis": func(context.Context) error { calls++; return errors.New("secret dependency detail") }}, time.Second)
	live := httptest.NewRecorder()
	gate.ServeHTTP(live, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if live.Code != http.StatusOK || calls != 0 {
		t.Fatal("liveness depended on downstream state")
	}
	ready := httptest.NewRecorder()
	gate.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusServiceUnavailable || strings.Contains(ready.Body.String(), "secret") {
		t.Fatalf("unsafe readiness: %d %s", ready.Code, ready.Body.String())
	}
	gate = health.GateReadiness(next, map[string]health.Checker{"redis": func(context.Context) error { return nil }}, time.Second)
	ready = httptest.NewRecorder()
	gate.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusTeapot {
		t.Fatal("dependency checks bypassed the original readiness decision")
	}
}

func TestReadinessRejectsTCPAcceptorWithoutMySQLProtocol(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		accepted <- struct{}{}
		<-release // Accept TCP but never speak the MySQL greeting protocol.
	}()
	db, err := sql.Open("mysql", "healthprobe@tcp("+listener.Addr().String()+")/")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gate := health.GateReadiness(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }), map[string]health.Checker{"mysql": db.PingContext}, 50*time.Millisecond)
	response := httptest.NewRecorder()
	gate.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	select {
	case <-accepted:
	default:
		t.Fatal("test did not establish TCP")
	}
	if response.Code != http.StatusServiceUnavailable {
		t.Fatal("TCP acceptance without a database protocol was treated as ready")
	}
}

func TestLivenessReturnsOK(t *testing.T) {
	recorder := httptest.NewRecorder()
	health.LivenessHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", recorder.Code)
	}
}
