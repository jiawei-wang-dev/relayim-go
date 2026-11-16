package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
)

var (
	ErrSlowClient       = errors.New("realtime client send queue is full")
	ErrConnectionClosed = errors.New("realtime connection is closed")
)

type Socket interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(int, []byte) error
	SetReadLimit(int64)
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
	SetPongHandler(func(string) error)
	Close() error
}

type FrameHandler interface {
	Handle(context.Context, *Connection, []byte) []byte
}

type ConnectionOptions struct {
	UserID                                                int64
	SessionID, ConnectionID, NodeID                       string
	Socket                                                Socket
	Routes                                                RouteStore
	Handler                                               FrameHandler
	SendQueueSize                                         int
	WriteWait, PongWait, PingPeriod, LeaseTTL, LeaseRenew time.Duration
	MaxMessageBytes                                       int64
	Metrics                                               *relaymetrics.Metrics
	StringIDs                                             bool
}

type Connection struct {
	userID                                                int64
	sessionID, connectionID, nodeID                       string
	socket                                                Socket
	routes                                                RouteStore
	handler                                               FrameHandler
	send                                                  chan []byte
	ctx                                                   context.Context
	cancel                                                context.CancelFunc
	closeOnce                                             sync.Once
	wg                                                    sync.WaitGroup
	writeWait, pongWait, pingPeriod, leaseTTL, leaseRenew time.Duration
	maxMessageBytes                                       int64
	createdAt                                             time.Time
	lastActivity                                          atomic.Int64
	disconnectReason                                      atomic.Value
	metrics                                               *relaymetrics.Metrics
	stringIDs                                             bool
	validateSession                                       func(context.Context) error
	authTimeout                                           time.Duration
}

func NewConnection(parent context.Context, options ConnectionOptions) (*Connection, error) {
	if parent == nil || options.UserID <= 0 || options.SessionID == "" || options.ConnectionID == "" || options.NodeID == "" || options.Socket == nil || options.Routes == nil || options.Handler == nil || options.SendQueueSize < 1 {
		return nil, errors.New("invalid realtime connection options")
	}
	ctx, cancel := context.WithCancel(parent)
	now := time.Now().UTC()
	connection := &Connection{userID: options.UserID, sessionID: options.SessionID, connectionID: options.ConnectionID, nodeID: options.NodeID, socket: options.Socket, routes: options.Routes, handler: options.Handler, send: make(chan []byte, options.SendQueueSize), ctx: ctx, cancel: cancel, writeWait: options.WriteWait, pongWait: options.PongWait, pingPeriod: options.PingPeriod, leaseTTL: options.LeaseTTL, leaseRenew: options.LeaseRenew, maxMessageBytes: options.MaxMessageBytes, createdAt: now, metrics: options.Metrics}
	connection.lastActivity.Store(now.UnixMilli())
	connection.stringIDs = options.StringIDs
	connection.disconnectReason.Store("client_close")
	return connection, nil
}

func (c *Connection) UserID() int64         { return c.userID }
func (c *Connection) ID() string            { return c.connectionID }
func (c *Connection) SessionID() string     { return c.sessionID }
func (c *Connection) Done() <-chan struct{} { return c.ctx.Done() }

func (c *Connection) Enqueue(payload []byte) error {
	if len(payload) == 0 {
		return errors.New("realtime payload is empty")
	}
	var copyPayload []byte
	if c.stringIDs {
		var err error
		copyPayload, err = wireid.StringIDs(payload)
		if err != nil {
			return err
		}
	} else {
		copyPayload = append([]byte(nil), payload...)
	}
	select {
	case <-c.ctx.Done():
		return ErrConnectionClosed
	case c.send <- copyPayload:
		return nil
	default:
		if c.metrics != nil {
			c.metrics.WebSocketQueueFull(c.nodeID)
		}
		c.CloseWithReason("slow_client")
		return ErrSlowClient
	}
}

func (c *Connection) Close() { c.closeOnce.Do(c.cancel) }
func (c *Connection) CloseWithReason(reason string) {
	c.disconnectReason.Store(reason)
	c.Close()
}
func (c *Connection) DisconnectReason() string { return c.disconnectReason.Load().(string) }

func (c *Connection) Run() {
	c.wg.Add(2)
	go c.readPump()
	go c.writePump()
	c.wg.Wait()
	c.Close()
}

func (c *Connection) readPump() {
	defer c.wg.Done()
	defer c.Close()
	c.socket.SetReadLimit(c.maxMessageBytes)
	_ = c.socket.SetReadDeadline(time.Now().Add(c.pongWait))
	c.socket.SetPongHandler(func(string) error {
		c.lastActivity.Store(time.Now().UTC().UnixMilli())
		return c.socket.SetReadDeadline(time.Now().Add(c.pongWait))
	})
	for {
		messageType, payload, err := c.socket.ReadMessage()
		if err != nil {
			return
		}
		c.lastActivity.Store(time.Now().UTC().UnixMilli())
		if messageType != websocket.TextMessage && messageType != websocket.BinaryMessage {
			continue
		}
		if !c.sessionValid() {
			return
		}
		owned, ownershipErr := c.routes.Owned(c.ctx, c.userID, c.connectionID)
		if ownershipErr != nil || !owned {
			c.disconnectReason.Store("route_lost")
			return
		}
		response := c.handler.Handle(c.ctx, c, payload)
		if len(response) > 0 {
			if err = c.Enqueue(response); err != nil {
				return
			}
		}
	}
}

func (c *Connection) writePump() {
	defer c.wg.Done()
	defer c.closeSocket()
	pingTicker := time.NewTicker(c.pingPeriod)
	renewTicker := time.NewTicker(c.leaseRenew)
	defer pingTicker.Stop()
	defer renewTicker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case payload := <-c.send:
			if err := c.socket.SetWriteDeadline(time.Now().Add(c.writeWait)); err != nil {
				c.CloseWithReason("write_timeout")
				return
			}
			if err := c.socket.WriteMessage(websocket.TextMessage, payload); err != nil {
				c.CloseWithReason("write_timeout")
				return
			}
		case <-pingTicker.C:
			if err := c.socket.SetWriteDeadline(time.Now().Add(c.writeWait)); err != nil {
				c.CloseWithReason("write_timeout")
				return
			}
			if err := c.socket.WriteMessage(websocket.PingMessage, nil); err != nil {
				c.CloseWithReason("write_timeout")
				return
			}
		case <-renewTicker.C:
			if !c.sessionValid() {
				return
			}
			expires := time.Now().Add(c.leaseTTL).UTC().UnixMilli()
			if err := c.routes.Renew(c.ctx, c.userID, c.connectionID, expires, c.leaseTTL); err != nil {
				c.CloseWithReason("route_lost")
				return
			}
		}
	}
}

// Only writePump writes control frames, including early exits on auth failure.
func (c *Connection) closeSocket() {
	code := websocket.CloseNormalClosure
	if c.DisconnectReason() == "auth_revoked" {
		code = websocket.ClosePolicyViolation
	}
	_ = c.socket.SetWriteDeadline(time.Now().Add(c.writeWait))
	_ = c.socket.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(code, "connection closed"))
	_ = c.socket.Close()
}

func (c *Connection) sessionValid() bool {
	if c.validateSession == nil {
		return true
	} // Test/non-server connections.
	ctx, cancel := context.WithTimeout(c.ctx, c.authTimeout)
	defer cancel()
	if err := c.validateSession(ctx); err != nil {
		c.CloseWithReason("auth_revoked")
		return false
	}
	return true
}

type ChannelManager struct {
	mu          sync.RWMutex
	connections map[int64]*Connection
	metrics     *relaymetrics.Metrics
}

func NewChannelManager(metric ...*relaymetrics.Metrics) *ChannelManager {
	manager := &ChannelManager{connections: make(map[int64]*Connection)}
	if len(metric) > 0 {
		manager.metrics = metric[0]
	}
	return manager
}

func (m *ChannelManager) Register(connection *Connection) *Connection {
	m.mu.Lock()
	previous := m.connections[connection.userID]
	m.connections[connection.userID] = connection
	m.mu.Unlock()
	if m.metrics != nil {
		m.metrics.WebSocketRegistered(connection.nodeID, previous != nil)
	}
	if previous != nil && previous != connection {
		if m.metrics != nil {
			m.metrics.WebSocketDisconnectOnly(previous.nodeID, "replaced")
		}
		previous.CloseWithReason("replaced")
	}
	return previous
}

func (m *ChannelManager) Get(userID int64) (*Connection, bool) {
	m.mu.RLock()
	connection, ok := m.connections[userID]
	m.mu.RUnlock()
	return connection, ok
}
func (m *ChannelManager) Remove(userID int64, connectionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.connections[userID]
	if !ok || current.connectionID != connectionID {
		return false
	}
	delete(m.connections, userID)
	if m.metrics != nil {
		m.metrics.WebSocketRemoved(current.nodeID, current.DisconnectReason())
	}
	return true
}
func (m *ChannelManager) Rollback(userID int64, connectionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.connections[userID]
	if !ok || current.connectionID != connectionID {
		return false
	}
	delete(m.connections, userID)
	if m.metrics != nil {
		m.metrics.WebSocketRollback(current.nodeID)
	}
	return true
}
func (m *ChannelManager) Count() int { m.mu.RLock(); defer m.mu.RUnlock(); return len(m.connections) }
func (m *ChannelManager) CloseAll() {
	m.mu.Lock()
	items := make([]*Connection, 0, len(m.connections))
	for _, item := range m.connections {
		items = append(items, item)
	}
	m.connections = make(map[int64]*Connection)
	m.mu.Unlock()
	for _, item := range items {
		if m.metrics != nil {
			m.metrics.WebSocketRemoved(item.nodeID, "server_shutdown")
		}
		item.CloseWithReason("server_shutdown")
	}
}

type Outbound struct {
	Type            string `json:"type"`
	Success         bool   `json:"success"`
	Code            string `json:"code,omitempty"`
	MessageID       int64  `json:"messageId,omitempty"`
	SessionID       int64  `json:"sessionId,omitempty"`
	CreatedTime     string `json:"createdTime,omitempty"`
	ClientMessageID string `json:"clientMessageId,omitempty"`
}

func marshalOutbound(value Outbound) []byte { payload, _ := json.Marshal(value); return payload }
