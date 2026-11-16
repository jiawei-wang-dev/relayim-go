package health

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

const (
	StatusOK       = "ok"
	StatusReady    = "ready"
	StatusNotReady = "not_ready"
)

type Checker func(context.Context) error

// GateReadiness adds real dependency protocol checks without changing liveness
// or replacing the wrapped handler's own readiness conditions. A TCP proxy
// accepting a socket is not proof that Redis/MySQL/S3 is operational.
func GateReadiness(next http.Handler, checkers map[string]Checker, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/readyz" {
			next.ServeHTTP(w, request)
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()
		for name, check := range checkers {
			if check == nil || check(ctx) != nil {
				writeJSON(w, http.StatusServiceUnavailable, Report{Status: StatusNotReady, Components: map[string]string{name: StatusNotReady}})
				return
			}
		}
		next.ServeHTTP(w, request)
	})
}

type Report struct {
	Status     string            `json:"status"`
	Components map[string]string `json:"components,omitempty"`
}

func LivenessHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, Report{Status: StatusOK})
	})
}

func ReadinessHandler(checkers map[string]Checker, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()

		components := make(map[string]string, len(checkers))
		names := make([]string, 0, len(checkers))
		for name := range checkers {
			names = append(names, name)
		}
		sort.Strings(names)

		ready := true
		for _, name := range names {
			checker := checkers[name]
			if checker == nil || checker(ctx) != nil {
				components[name] = StatusNotReady
				ready = false
				continue
			}
			components[name] = StatusReady
		}
		if !ready {
			writeJSON(w, http.StatusServiceUnavailable, Report{Status: StatusNotReady, Components: components})
			return
		}
		writeJSON(w, http.StatusOK, Report{Status: StatusReady, Components: components})
	})
}

func writeJSON(w http.ResponseWriter, status int, report Report) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(report)
}
