package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

type Node struct {
	ID      string
	Address string
}
type Snapshot struct {
	Nodes    []Node
	Revision int64
}
type Event struct {
	Node   Node
	Delete bool
	Err    error
}

type Source interface {
	Snapshot(context.Context, string) (Snapshot, error)
	Watch(context.Context, string, int64) <-chan Event
	Close() error
}

type Resolver struct {
	prefix   string
	source   Source
	mu       sync.RWMutex
	nodes    []Node
	revision int64
	ready    bool
	cursor   atomic.Uint64
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	closed   chan struct{}
}

func NewResolver(parent context.Context, prefix string, source Source) (*Resolver, error) {
	if parent == nil || source == nil {
		return nil, errors.New("discovery context and source are required")
	}
	if !strings.HasPrefix(prefix, "/relayim/services/") {
		return nil, errors.New("discovery prefix must use /relayim/services/")
	}
	ctx, cancel := context.WithCancel(parent)
	r := &Resolver{prefix: strings.TrimRight(prefix, "/") + "/", source: source, cancel: cancel, closed: make(chan struct{})}
	initial, err := source.Snapshot(ctx, r.prefix)
	if err != nil {
		cancel()
		_ = source.Close()
		return nil, fmt.Errorf("load discovery snapshot: %w", err)
	}
	r.replace(initial)
	r.wg.Add(1)
	go r.run(ctx)
	return r, nil
}

func (r *Resolver) run(ctx context.Context) {
	defer r.wg.Done()
	defer close(r.closed)
	backoff := 50 * time.Millisecond
	for {
		watch := r.source.Watch(ctx, r.prefix, r.currentRevision()+1)
		for event := range watch {
			if event.Err != nil {
				break
			}
			r.apply(event)
		}
		if ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		snapshot, err := r.source.Snapshot(ctx, r.prefix)
		if err == nil {
			r.replace(snapshot)
			backoff = 50 * time.Millisecond
		} else if backoff < time.Second {
			backoff *= 2
		}
	}
}

func (r *Resolver) replace(snapshot Snapshot) {
	nodes := validNodes(snapshot.Nodes)
	r.mu.Lock()
	r.nodes = nodes
	r.revision = snapshot.Revision
	r.ready = true
	r.mu.Unlock()
}
func (r *Resolver) apply(event Event) {
	if event.Node.ID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	values := make(map[string]Node, len(r.nodes))
	for _, node := range r.nodes {
		values[node.ID] = node
	}
	if event.Delete {
		delete(values, event.Node.ID)
	} else if event.Node.Address != "" {
		values[event.Node.ID] = event.Node
	}
	r.nodes = r.nodes[:0]
	for _, node := range values {
		r.nodes = append(r.nodes, node)
	}
	sort.Slice(r.nodes, func(i, j int) bool { return r.nodes[i].ID < r.nodes[j].ID })
}
func validNodes(nodes []Node) []Node {
	result := make([]Node, 0, len(nodes))
	seen := map[string]bool{}
	for _, node := range nodes {
		if node.ID == "" || node.Address == "" || seen[node.ID] {
			continue
		}
		seen[node.ID] = true
		result = append(result, node)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}
func (r *Resolver) currentRevision() int64 { r.mu.RLock(); defer r.mu.RUnlock(); return r.revision }
func (r *Resolver) Nodes() []Node {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Node(nil), r.nodes...)
}
func (r *Resolver) Ready() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ready && len(r.nodes) > 0
}
func (r *Resolver) Next() (Node, error) {
	nodes := r.Nodes()
	if len(nodes) == 0 {
		return Node{}, errors.New("no service instance is available")
	}
	index := r.cursor.Add(1) - 1
	return nodes[index%uint64(len(nodes))], nil
}
func (r *Resolver) Stable(key string) (Node, error) {
	nodes := r.Nodes()
	if len(nodes) == 0 {
		return Node{}, errors.New("no service instance is available")
	}
	var selected Node
	var score uint64
	for index, node := range nodes {
		sum := sha256.Sum256([]byte(key + "\x00" + node.ID))
		candidate := binary.BigEndian.Uint64(sum[:8])
		if index == 0 || candidate > score {
			selected, score = node, candidate
		}
	}
	return selected, nil
}
func (r *Resolver) Close() error {
	if r == nil {
		return nil
	}
	r.cancel()
	r.wg.Wait()
	return r.source.Close()
}
func (r *Resolver) Done() <-chan struct{} { return r.closed }

type EtcdSource struct{ client *clientv3.Client }

func NewEtcdSource(endpoints []string, dialTimeout time.Duration) (*EtcdSource, error) {
	if len(endpoints) == 0 || dialTimeout <= 0 {
		return nil, errors.New("etcd discovery configuration is invalid")
	}
	client, err := clientv3.New(clientv3.Config{Endpoints: endpoints, DialTimeout: dialTimeout})
	if err != nil {
		return nil, fmt.Errorf("initialize etcd discovery client: %w", err)
	}
	return &EtcdSource{client}, nil
}
func (s *EtcdSource) Snapshot(ctx context.Context, prefix string) (Snapshot, error) {
	response, err := s.client.Get(ctx, prefix, clientv3.WithPrefix())
	if err != nil {
		return Snapshot{}, err
	}
	nodes := make([]Node, 0, len(response.Kvs))
	for _, kv := range response.Kvs {
		nodes = append(nodes, Node{ID: string(kv.Key), Address: string(kv.Value)})
	}
	return Snapshot{Nodes: nodes, Revision: response.Header.Revision}, nil
}
func (s *EtcdSource) Watch(ctx context.Context, prefix string, revision int64) <-chan Event {
	output := make(chan Event)
	stream := s.client.Watch(ctx, prefix, clientv3.WithPrefix(), clientv3.WithRev(revision))
	go func() {
		defer close(output)
		for response := range stream {
			if err := response.Err(); err != nil {
				select {
				case output <- Event{Err: err}:
				case <-ctx.Done():
				}
				return
			}
			for _, event := range response.Events {
				item := Event{Node: Node{ID: string(event.Kv.Key), Address: string(event.Kv.Value)}, Delete: event.Type == clientv3.EventTypeDelete}
				select {
				case output <- item:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return output
}
func (s *EtcdSource) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}
