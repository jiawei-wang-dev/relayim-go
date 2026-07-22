package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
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
}

func NewConnection(parent context.Context, options ConnectionOptions) (*Connection, error) {
	if parent == nil || options.UserID <= 0 || options.SessionID == "" || options.ConnectionID == "" || options.NodeID == "" || options.Socket == nil || options.Routes == nil || options.Handler == nil || options.SendQueueSize < 1 {
		return nil, errors.New("invalid realtime connection options")
	}
	ctx, cancel := context.WithCancel(parent)
	now := time.Now().UTC()
	connection := &Connection{userID: options.UserID, sessionID: options.SessionID, connectionID: options.ConnectionID, nodeID: options.NodeID, socket: options.Socket, routes: options.Routes, handler: options.Handler, send: make(chan []byte, options.SendQueueSize), ctx: ctx, cancel: cancel, writeWait: options.WriteWait, pongWait: options.PongWait, pingPeriod: options.PingPeriod, leaseTTL: options.LeaseTTL, leaseRenew: options.LeaseRenew, maxMessageBytes: options.MaxMessageBytes, createdAt: now}
	connection.lastActivity.Store(now.UnixMilli())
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
	copyPayload := append([]byte(nil), payload...)
	select {
	case <-c.ctx.Done():
		return ErrConnectionClosed
	case c.send <- copyPayload:
		return nil
	default:
		c.Close()
		return ErrSlowClient
	}
}

func (c *Connection) Close() { c.closeOnce.Do(c.cancel) }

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
		owned, ownershipErr := c.routes.Owned(c.ctx, c.userID, c.connectionID)
		if ownershipErr != nil || !owned {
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
	defer c.socket.Close()
	pingTicker := time.NewTicker(c.pingPeriod)
	renewTicker := time.NewTicker(c.leaseRenew)
	defer pingTicker.Stop()
	defer renewTicker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			_ = c.socket.SetWriteDeadline(time.Now().Add(c.writeWait))
			_ = c.socket.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "connection closed"))
			return
		case payload := <-c.send:
			if err := c.socket.SetWriteDeadline(time.Now().Add(c.writeWait)); err != nil {
				c.Close()
				return
			}
			if err := c.socket.WriteMessage(websocket.TextMessage, payload); err != nil {
				c.Close()
				return
			}
		case <-pingTicker.C:
			if err := c.socket.SetWriteDeadline(time.Now().Add(c.writeWait)); err != nil {
				c.Close()
				return
			}
			if err := c.socket.WriteMessage(websocket.PingMessage, nil); err != nil {
				c.Close()
				return
			}
		case <-renewTicker.C:
			expires := time.Now().Add(c.leaseTTL).UTC().UnixMilli()
			if err := c.routes.Renew(c.ctx, c.userID, c.connectionID, expires, c.leaseTTL); err != nil {
				c.Close()
				return
			}
		}
	}
}

type ChannelManager struct {
	mu          sync.RWMutex
	connections map[int64]*Connection
}

func NewChannelManager() *ChannelManager {
	return &ChannelManager{connections: make(map[int64]*Connection)}
}

func (m *ChannelManager) Register(connection *Connection) *Connection {
	m.mu.Lock()
	previous := m.connections[connection.userID]
	m.connections[connection.userID] = connection
	m.mu.Unlock()
	if previous != nil && previous != connection {
		previous.Close()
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
		item.Close()
	}
}

type Outbound struct {
	Type            string `json:"type"`
	Success         bool   `json:"success"`
	Code            string `json:"code,omitempty"`
	MessageID       int64  `json:"messageId,omitempty"`
	CreatedTime     string `json:"createdTime,omitempty"`
	ClientMessageID string `json:"clientMessageId,omitempty"`
}

func marshalOutbound(value Outbound) []byte { payload, _ := json.Marshal(value); return payload }
