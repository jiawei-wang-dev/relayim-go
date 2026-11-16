package kafka

import (
	"context"
	"net"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

func TestProducerRequiresBrokerAcknowledgementAndStableKeyPartition(t *testing.T) {
	p := newConfirmedProducer([]string{"127.0.0.1:1"}, "messages")
	defer p.Close()
	if p.writer.RequiredAcks != kafkago.RequireAll || p.writer.Async {
		t.Fatal("producer may acknowledge before broker confirmation")
	}
	if _, ok := p.writer.Balancer.(*kafkago.Hash); !ok {
		t.Fatal("session key does not pin messages and receipts to one partition")
	}
	partitions := []int{0, 1, 2}
	for i := 0; i < 30; i++ {
		if got := p.writer.Balancer.Balance(kafkago.Message{Key: []byte("session-42")}, partitions...); got != p.writer.Balancer.Balance(kafkago.Message{Key: []byte("session-42")}, partitions...) {
			t.Fatal("unstable partition")
		}
	}
}

func TestProducerCannotReportSuccessWithoutBroker(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	p := newConfirmedProducer([]string{address}, "messages")
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := p.KPush(ctx, "session-42", `{"eventId":"1"}`); err == nil {
		t.Fatal("unreachable broker returned success")
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if err := p.KPush(ctx, "session-42", `{"eventId":"1"}`); err == nil {
		t.Fatal("canceled publication returned success")
	}
}
