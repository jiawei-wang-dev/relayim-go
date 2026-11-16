package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
)

type Server struct {
	config   Config
	auth     *Authenticator
	manager  *ChannelManager
	routes   RouteStore
	handler  FrameHandler
	ids      MessageIDGenerator
	upgrader websocket.Upgrader
	ready    atomic.Bool
	metrics  *relaymetrics.Metrics
}

func NewServer(config Config, authenticator *Authenticator, manager *ChannelManager, routes RouteStore, handler FrameHandler, ids MessageIDGenerator, metric ...*relaymetrics.Metrics) (*Server, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if authenticator == nil || manager == nil || routes == nil || handler == nil || ids == nil {
		return nil, errors.New("realtime server dependencies are required")
	}
	origins := make(map[string]struct{}, len(config.AllowedOrigins))
	for _, origin := range config.AllowedOrigins {
		origins[origin] = struct{}{}
	}
	server := &Server{config: config, auth: authenticator, manager: manager, routes: routes, handler: handler, ids: ids}
	if len(metric) > 0 {
		server.metrics = metric[0]
	}
	server.upgrader = websocket.Upgrader{HandshakeTimeout: config.WriteWait, ReadBufferSize: 4096, WriteBufferSize: 4096, Subprotocols: []string{wireid.WebSocketProtocol}, CheckOrigin: func(request *http.Request) bool { _, ok := origins[request.Header.Get("Origin")]; return ok }}
	server.ready.Store(true)
	return server, nil
}

func (s *Server) SetReady(ready bool) { s.ready.Store(ready) }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writeRealtimeJSON(writer, http.StatusOK, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(writer http.ResponseWriter, _ *http.Request) {
		if !s.ready.Load() {
			writeRealtimeJSON(writer, http.StatusServiceUnavailable, map[string]any{"status": "not_ready"})
			return
		}
		writeRealtimeJSON(writer, http.StatusOK, map[string]any{"status": "ready"})
	})
	mux.HandleFunc("GET /ws/chat", s.serveWS)
	if s.metrics != nil {
		mux.Handle("GET /metrics", s.metrics.Handler())
		return s.metrics.HTTPMiddleware(mux)
	}
	return mux
}

func (s *Server) serveWS(writer http.ResponseWriter, request *http.Request) {
	if !s.ready.Load() {
		if s.metrics != nil {
			s.metrics.WebSocketConnect(s.config.NodeID, "failed")
		}
		http.Error(writer, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	identity, validateSession, err := s.auth.AuthenticateConnection(request)
	if err != nil {
		if s.metrics != nil {
			s.metrics.WebSocketConnect(s.config.NodeID, "failed")
		}
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
		return
	}
	connectionID := connectionID(s.config.NodeID, s.ids.NextID())
	lease := RouteLease{UserID: identity.UserID, NodeID: s.config.NodeID, ConnectionID: connectionID, SessionID: identity.SessionID, ExpiresAt: time.Now().Add(s.config.LeaseTTL).UTC().UnixMilli()}
	socket, err := s.upgrader.Upgrade(writer, request, nil)
	if err != nil {
		if s.metrics != nil {
			s.metrics.WebSocketConnect(s.config.NodeID, "failed")
		}
		return
	}
	connection, err := NewConnection(request.Context(), ConnectionOptions{UserID: identity.UserID, SessionID: identity.SessionID, ConnectionID: connectionID, NodeID: s.config.NodeID, Socket: socket, Routes: s.routes, Handler: s.handler, SendQueueSize: s.config.SendQueueSize, WriteWait: s.config.WriteWait, PongWait: s.config.PongWait, PingPeriod: s.config.PingPeriod, LeaseTTL: s.config.LeaseTTL, LeaseRenew: s.config.LeaseRenew, MaxMessageBytes: s.config.MaxMessageBytes, Metrics: s.metrics, StringIDs: socket.Subprotocol() == wireid.WebSocketProtocol})
	if err != nil {
		if s.metrics != nil {
			s.metrics.WebSocketConnect(s.config.NodeID, "failed")
		}
		_ = socket.Close()
		return
	}
	connection.validateSession = validateSession
	connection.authTimeout = s.config.RPCTimeout
	s.manager.Register(connection)
	leaseCtx, cancel := context.WithTimeout(request.Context(), s.config.RPCTimeout)
	err = s.routes.Register(leaseCtx, lease, s.config.LeaseTTL)
	cancel()
	if err != nil {
		if s.metrics != nil {
			s.metrics.WebSocketConnect(s.config.NodeID, "failed")
		}
		s.manager.Rollback(identity.UserID, connectionID)
		connection.Close()
		_ = socket.Close()
		return
	}
	if s.metrics != nil {
		s.metrics.WebSocketConnect(s.config.NodeID, "success")
	}
	connection.Run()
	s.manager.Remove(identity.UserID, connectionID)
	cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(request.Context()), s.config.RPCTimeout)
	_ = s.routes.Delete(cleanupCtx, identity.UserID, connectionID)
	cleanupCancel()
}

func (s *Server) Shutdown() { s.ready.Store(false); s.manager.CloseAll() }

func writeRealtimeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
