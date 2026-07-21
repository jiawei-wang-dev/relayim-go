package offline

import (
	"context"
	"errors"
	"testing"
	"time"

	protocol "github.com/withlin/canal-go/protocol"
	entry "github.com/withlin/canal-go/protocol/entry"
	"google.golang.org/protobuf/proto"
)

type fakeCanal struct {
	message                *protocol.Message
	connectErr, errorOnGet error
	acks, rollbacks        []int64
	cancel                 context.CancelFunc
	sent                   bool
}

func (f *fakeCanal) Connect() error       { return f.connectErr }
func (*fakeCanal) Subscribe(string) error { return nil }
func (f *fakeCanal) GetWithOutAck(int32, *int64, *int32) (*protocol.Message, error) {
	if f.errorOnGet != nil {
		return nil, f.errorOnGet
	}
	if !f.sent {
		f.sent = true
		return f.message, nil
	}
	<-time.After(time.Millisecond)
	return &protocol.Message{Id: -1}, nil
}
func (f *fakeCanal) Ack(id int64) error {
	f.acks = append(f.acks, id)
	if f.cancel != nil {
		f.cancel()
	}
	return nil
}
func (f *fakeCanal) RollBack(id int64) error {
	f.rollbacks = append(f.rollbacks, id)
	if f.cancel != nil {
		f.cancel()
	}
	return nil
}
func (*fakeCanal) DisConnection() error { return nil }

type fakeCanalRecorder struct{ count int }

func (f *fakeCanalRecorder) RecordCanalError(context.Context, int64, string) error {
	f.count++
	return nil
}
func canalConfig() CanalConfig {
	return CanalConfig{Address: "127.0.0.1", Port: 11111, Destination: "relayim", Schema: "relayim", Table: "message", SocketTimeout: time.Second, IdleTimeout: time.Second, MinBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond, BatchSize: 10}
}
func messageEntry(t *testing.T, schema, table string, valid bool) entry.Entry {
	t.Helper()
	columns := []*entry.Column{{Name: "message_id", Value: "51"}, {Name: "sender_id", Value: "2"}, {Name: "session_id", Value: "9"}, {Name: "type", Value: "1"}, {Name: "content", Value: "safe message"}, {Name: "session_type", Value: "0"}, {Name: "created_time", Value: "2026-07-22 01:02:03.004"}}
	if !valid {
		columns = columns[:2]
	}
	change := &entry.RowChange{EventTypePresent: &entry.RowChange_EventType{EventType: entry.EventType_INSERT}, RowDatas: []*entry.RowData{{AfterColumns: columns}}}
	value, err := proto.Marshal(change)
	if err != nil {
		t.Fatal(err)
	}
	return entry.Entry{Header: &entry.Header{SchemaName: schema, TableName: table}, EntryTypePresent: &entry.Entry_EntryType{EntryType: entry.EntryType_ROWDATA}, StoreValue: value}
}
func TestCanalACKsOnlyAfterHotCacheWriteAndFiltersTables(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	connector := &fakeCanal{message: &protocol.Message{Id: 7, Entries: []entry.Entry{messageEntry(t, "other", "message", true), messageEntry(t, "relayim", "message", true)}}, cancel: cancel}
	cache := &fakeCache{}
	runner, _ := NewCanalRunner(canalConfig(), func() CanalConnector { return connector }, cache, &fakeCanalRecorder{})
	if err := runner.consume(ctx, connector); err != nil {
		t.Fatal(err)
	}
	if len(cache.rows) != 1 || len(connector.acks) != 1 || len(connector.rollbacks) != 0 {
		t.Fatalf("rows=%d ACK=%v rollback=%v", len(cache.rows), connector.acks, connector.rollbacks)
	}
}
func TestCanalRollsBackRedisFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	connector := &fakeCanal{message: &protocol.Message{Id: 8, Entries: []entry.Entry{messageEntry(t, "relayim", "message", true)}}, cancel: cancel}
	cache := &fakeCache{err: errors.New("redis unavailable")}
	runner, _ := NewCanalRunner(canalConfig(), func() CanalConnector { return connector }, cache, &fakeCanalRecorder{})
	err := runner.consume(ctx, connector)
	if err == nil || len(connector.acks) != 0 || len(connector.rollbacks) != 1 {
		t.Fatalf("err=%v ACK=%v rollback=%v", err, connector.acks, connector.rollbacks)
	}
}
func TestCanalPermanentRowErrorIsRecordedThenACKed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	connector := &fakeCanal{message: &protocol.Message{Id: 9, Entries: []entry.Entry{messageEntry(t, "relayim", "message", false)}}, cancel: cancel}
	recorder := &fakeCanalRecorder{}
	runner, _ := NewCanalRunner(canalConfig(), func() CanalConnector { return connector }, &fakeCache{}, recorder)
	if err := runner.consume(ctx, connector); err != nil {
		t.Fatal(err)
	}
	if recorder.count != 1 || len(connector.acks) != 1 {
		t.Fatalf("recorded=%d ACK=%v", recorder.count, connector.acks)
	}
}
func TestCanalRunnerReconnectsAfterStartupFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	first := &fakeCanal{connectErr: errors.New("down")}
	second := &fakeCanal{message: &protocol.Message{Id: 10, Entries: []entry.Entry{messageEntry(t, "relayim", "message", true)}}, cancel: cancel}
	calls := 0
	runner, _ := NewCanalRunner(canalConfig(), func() CanalConnector {
		calls++
		if calls == 1 {
			return first
		}
		return second
	}, &fakeCache{}, &fakeCanalRecorder{})
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not reconnect")
	}
	if calls < 2 {
		t.Fatalf("factory calls=%d", calls)
	}
}
