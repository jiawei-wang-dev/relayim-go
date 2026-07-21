package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/middleware"
)

type panicReporter struct {
	called bool
}

func (r *panicReporter) ReportRecoveredPanic() {
	r.called = true
}

func TestRecoverBoundaryContainsPanic(t *testing.T) {
	reporter := &panicReporter{}
	handler := middleware.RecoverBoundary(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("must not escape the transport boundary")
	}), reporter)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected status: %d", recorder.Code)
	}
	if !reporter.called {
		t.Fatal("panic reporter was not called")
	}
}
