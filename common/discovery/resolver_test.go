package discovery

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fakeSource struct {
	mu       sync.Mutex
	snapshot Snapshot
	watch    chan Event
	closed   bool
}

func (f *fakeSource) Snapshot(context.Context, string) (Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshot, nil
}
func (f *fakeSource) Watch(ctx context.Context, _ string, _ int64) <-chan Event {
	output := make(chan Event)
	go func() {
		defer close(output)
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-f.watch:
				if !ok {
					return
				}
				select {
				case output <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return output
}
func (f *fakeSource) Close() error { f.mu.Lock(); defer f.mu.Unlock(); f.closed = true; return nil }
func TestResolverEmptySingleAndRoundRobin(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{}, watch: make(chan Event, 4)}
	resolver, err := NewResolver(context.Background(), "/relayim/services/user-api", source)
	if err != nil {
		t.Fatal(err)
	}
	defer resolver.Close()
	if _, err = resolver.Next(); err == nil {
		t.Fatal("empty discovery returned a node")
	}
	source.watch <- Event{Node: Node{ID: "a", Address: "a:1"}}
	source.watch <- Event{Node: Node{ID: "b", Address: "b:2"}}
	deadline := time.Now().Add(time.Second)
	for len(resolver.Nodes()) != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	first, _ := resolver.Next()
	second, _ := resolver.Next()
	if first.ID == second.ID {
		t.Fatalf("round robin returned %q twice", first.ID)
	}
}
func TestStableSelectionHasLimitedMigration(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{Nodes: []Node{{ID: "a", Address: "a"}, {ID: "b", Address: "b"}}}, watch: make(chan Event)}
	resolver, _ := NewResolver(context.Background(), "/relayim/services/realtime", source)
	before := make(map[string]string)
	for i := 0; i < 1000; i++ {
		key := string(rune(i))
		node, _ := resolver.Stable(key)
		before[key] = node.ID
	}
	resolver.apply(Event{Node: Node{ID: "c", Address: "c"}})
	changed := 0
	for key, old := range before {
		node, _ := resolver.Stable(key)
		if node.ID != old {
			changed++
		}
	}
	if changed < 200 || changed > 450 {
		t.Fatalf("unexpected migration ratio %d/1000", changed)
	}
	if err := resolver.Close(); err != nil {
		t.Fatal(err)
	}
	if !source.closed {
		t.Fatal("source not closed")
	}
}
func TestResolverRejectsBadSource(t *testing.T) {
	_, err := NewResolver(context.Background(), "bad", &fakeSource{})
	if err == nil {
		t.Fatal("invalid prefix accepted")
	}
}
