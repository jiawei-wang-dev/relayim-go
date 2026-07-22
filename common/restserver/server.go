package restserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
)

type Runtime struct {
	server     *rest.Server
	started    chan *http.Server
	serveError chan error
	startOnce  sync.Once
}

func New(name, listenAddr string, timeout time.Duration) (*Runtime, error) {
	if name == "" || timeout <= 0 {
		return nil, errors.New("go-zero REST name and timeout are required")
	}
	host, portText, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return nil, fmt.Errorf("parse go-zero REST listen address: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("go-zero REST listen port is invalid")
	}
	server, err := rest.NewServer(rest.RestConf{
		ServiceConf: service.ServiceConf{Name: name, Mode: service.ProMode},
		Host:        host,
		Port:        port,
		Timeout:     timeout.Milliseconds(),
		MaxConns:    10000,
		MaxBytes:    1 << 20,
		Middlewares: rest.MiddlewaresConf{
			MaxConns: true,
			Breaker:  true,
			Shedding: true,
			Timeout:  true,
			Recover:  true,
			MaxBytes: true,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("initialize go-zero REST server: %w", err)
	}
	return &Runtime{server: server, started: make(chan *http.Server, 1), serveError: make(chan error, 1)}, nil
}

func (r *Runtime) Server() *rest.Server { return r.server }

func (r *Runtime) EnableMetrics(metrics *relaymetrics.Metrics) error {
	if metrics == nil {
		return errors.New("metrics registry is required")
	}
	r.server.AddRoute(rest.Route{Method: http.MethodGet, Path: "/metrics", Handler: metrics.Handler().ServeHTTP})
	r.server.Use(func(next http.HandlerFunc) http.HandlerFunc {
		return metrics.HTTPMiddleware(next).ServeHTTP
	})
	return nil
}

func (r *Runtime) Start() <-chan error {
	r.startOnce.Do(func() {
		go func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					r.serveError <- fmt.Errorf("go-zero REST server failed: %v", recovered)
				}
			}()
			r.server.StartWithOpts(func(server *http.Server) { r.started <- server })
			r.serveError <- nil
		}()
	})
	return r.serveError
}

func (r *Runtime) Shutdown(ctx context.Context) error {
	select {
	case <-r.started:
	case err := <-r.serveError:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
	done := make(chan struct{})
	go func() {
		proc.Shutdown()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
