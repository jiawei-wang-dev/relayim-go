package health_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestLivenessReturnsOK(t *testing.T) {
	recorder := httptest.NewRecorder()
	health.LivenessHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", recorder.Code)
	}
}
