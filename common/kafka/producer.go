package kafka

import (
	"context"
	"strconv"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

type confirmedProducer struct{ writer *kafkago.Writer }

// kq.WithSyncPush only disables its local executor; its raw Writer still
// defaults to RequireNone. Keep PusherManager's interface, but explicitly wait
// for the broker/ISR acknowledgement and hash stable session keys.
func newConfirmedProducer(brokers []string, topic string) *confirmedProducer {
	return &confirmedProducer{writer: &kafkago.Writer{
		Addr: kafkago.TCP(brokers...), Topic: topic, Balancer: &kafkago.Hash{},
		RequiredAcks: kafkago.RequireAll, Async: false, Compression: kafkago.Snappy,
		BatchTimeout: 10 * time.Millisecond, MaxAttempts: 3,
		ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second,
	}}
}

func (p *confirmedProducer) Push(ctx context.Context, payload string) error {
	return p.KPush(ctx, strconv.FormatInt(time.Now().UnixNano(), 10), payload)
}
func (p *confirmedProducer) KPush(ctx context.Context, key, payload string) error {
	return p.writer.WriteMessages(ctx, kafkago.Message{Key: []byte(key), Value: []byte(payload)})
}
func (p *confirmedProducer) Close() error { return p.writer.Close() }
