package message

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	kafkago "github.com/segmentio/kafka-go"
)

type KafkaMessageReader interface {
	FetchMessage(context.Context) (kafkago.Message, error)
	CommitMessages(context.Context, ...kafkago.Message) error
	Close() error
}

type PayloadHandler interface {
	Handle(context.Context, []byte) error
}

type Consumer struct {
	reader     KafkaMessageReader
	handler    PayloadHandler
	minBackoff time.Duration
	maxBackoff time.Duration
	ready      atomic.Bool
	metrics    *relaymetrics.Metrics
	name       string
}

func NewConsumer(reader KafkaMessageReader, handler PayloadHandler, minBackoff, maxBackoff time.Duration) (*Consumer, error) {
	if reader == nil || handler == nil || minBackoff <= 0 || maxBackoff < minBackoff {
		return nil, errors.New("invalid Kafka consumer dependencies")
	}
	return &Consumer{reader: reader, handler: handler, minBackoff: minBackoff, maxBackoff: maxBackoff}, nil
}

func (c *Consumer) Ready() bool { return c.ready.Load() }
func (c *Consumer) SetMetrics(name string, metric *relaymetrics.Metrics) {
	c.name = name
	c.metrics = metric
}

func (c *Consumer) Run(ctx context.Context) error {
	c.ready.Store(true)
	defer c.ready.Store(false)
	fetchBackoff := c.minBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		message, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if c.metrics != nil {
				c.metrics.KafkaConsumer(c.name, "retry")
			}
			if ctx.Err() != nil {
				return nil
			}
			if !waitContext(ctx, fetchBackoff) {
				return nil
			}
			fetchBackoff = nextBackoff(fetchBackoff, c.maxBackoff)
			continue
		}
		fetchBackoff = c.minBackoff
		backoff := c.minBackoff
		for {
			err = c.handler.Handle(ctx, message.Value)
			if err == nil {
				break
			}
			if c.metrics != nil {
				c.metrics.KafkaConsumer(c.name, "retry")
			}
			if !waitContext(ctx, backoff) {
				return nil
			}
			backoff *= 2
			if backoff > c.maxBackoff {
				backoff = c.maxBackoff
			}
		}
		backoff = c.minBackoff
		for {
			if err = c.reader.CommitMessages(ctx, message); err == nil {
				break
			}
			if ctx.Err() != nil || !waitContext(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, c.maxBackoff)
		}
		if c.metrics != nil {
			c.metrics.KafkaConsumer(c.name, "success")
		}
	}
}

func nextBackoff(current, maximum time.Duration) time.Duration {
	if current >= maximum/2 {
		return maximum
	}
	return current * 2
}

func (c *Consumer) Close() error {
	c.ready.Store(false)
	return c.reader.Close()
}

func waitContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func NewKafkaReader(brokers []string, topic, group string, maxBytes int) *kafkago.Reader {
	return kafkago.NewReader(kafkago.ReaderConfig{Brokers: brokers, Topic: topic, GroupID: group, MinBytes: 1, MaxBytes: maxBytes, MaxWait: time.Second, CommitInterval: 0, StartOffset: kafkago.FirstOffset})
}
