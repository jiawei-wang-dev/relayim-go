package message

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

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
}

func NewConsumer(reader KafkaMessageReader, handler PayloadHandler, minBackoff, maxBackoff time.Duration) (*Consumer, error) {
	if reader == nil || handler == nil || minBackoff <= 0 || maxBackoff < minBackoff {
		return nil, errors.New("invalid Kafka consumer dependencies")
	}
	return &Consumer{reader: reader, handler: handler, minBackoff: minBackoff, maxBackoff: maxBackoff}, nil
}

func (c *Consumer) Ready() bool { return c.ready.Load() }

func (c *Consumer) Run(ctx context.Context) error {
	c.ready.Store(true)
	defer c.ready.Store(false)
	for {
		message, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("fetch Kafka message: %w", err)
		}
		backoff := c.minBackoff
		for {
			err = c.handler.Handle(ctx, message.Value)
			if err == nil {
				break
			}
			if !waitContext(ctx, backoff) {
				return nil
			}
			backoff *= 2
			if backoff > c.maxBackoff {
				backoff = c.maxBackoff
			}
		}
		if err = c.reader.CommitMessages(ctx, message); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("commit Kafka message: %w", err)
		}
	}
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
