package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/zeromicro/go-queue/kq"
)

var ErrPusherManagerClosed = errors.New("kafka pusher manager is closed")

type Config struct {
	Brokers []string
	Topics  []string
}

func (c Config) Validate() error {
	if len(c.Brokers) == 0 {
		return errors.New("kafka brokers must not be empty")
	}
	for _, broker := range c.Brokers {
		if strings.TrimSpace(broker) == "" {
			return errors.New("kafka broker address must not be blank")
		}
	}
	if len(c.Topics) == 0 {
		return errors.New("kafka topics must not be empty")
	}
	seen := make(map[string]struct{}, len(c.Topics))
	for _, topic := range c.Topics {
		topic = strings.TrimSpace(topic)
		if topic == "" {
			return errors.New("kafka topic must not be blank")
		}
		if _, exists := seen[topic]; exists {
			return fmt.Errorf("kafka topic %q is duplicated", topic)
		}
		seen[topic] = struct{}{}
	}
	return nil
}

type Producer interface {
	Push(context.Context, string) error
	KPush(context.Context, string, string) error
	Close() error
}

type ProducerFactory func(brokers []string, topic string) (Producer, error)

type PusherManager struct {
	mu        sync.RWMutex
	producers map[string]Producer
	closed    bool
}

func NewPusherManager(config Config) (*PusherManager, error) {
	return NewPusherManagerWithFactory(config, func(brokers []string, topic string) (Producer, error) {
		return kq.NewPusher(brokers, topic, kq.WithSyncPush()), nil
	})
}

func NewPusherManagerWithFactory(config Config, factory ProducerFactory) (*PusherManager, error) {
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("initialize kafka pusher manager: %w", err)
	}
	if factory == nil {
		return nil, errors.New("initialize kafka pusher manager: producer factory is nil")
	}

	manager := &PusherManager{producers: make(map[string]Producer, len(config.Topics))}
	for _, topic := range config.Topics {
		producer, err := factory(config.Brokers, topic)
		if err != nil {
			closeErr := manager.closeCreatedProducers()
			return nil, errors.Join(fmt.Errorf("initialize kafka topic %q: %w", topic, err), closeErr)
		}
		if producer == nil {
			closeErr := manager.closeCreatedProducers()
			return nil, errors.Join(fmt.Errorf("initialize kafka topic %q: factory returned nil producer", topic), closeErr)
		}
		manager.producers[topic] = producer
	}
	return manager, nil
}

func (m *PusherManager) Push(ctx context.Context, topic string, message any) error {
	return m.push(ctx, topic, "", message, false)
}

func (m *PusherManager) KPush(ctx context.Context, topic, key string, message any) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("kafka message key must not be blank")
	}
	return m.push(ctx, topic, key, message, true)
}

// KPushBytes publishes one already-encoded canonical event without applying a
// second JSON encoding layer.
func (m *PusherManager) KPushBytes(ctx context.Context, topic, key string, payload []byte) error {
	if ctx == nil {
		return errors.New("kafka push context is nil")
	}
	if strings.TrimSpace(key) == "" {
		return errors.New("kafka message key must not be blank")
	}
	if len(payload) == 0 || !json.Valid(payload) {
		return errors.New("kafka canonical payload must be valid JSON")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return ErrPusherManagerClosed
	}
	producer, exists := m.producers[topic]
	if !exists {
		return fmt.Errorf("kafka producer for topic %q is not configured", topic)
	}
	if err := producer.KPush(ctx, key, string(payload)); err != nil {
		return fmt.Errorf("push keyed kafka message to topic %q: %w", topic, err)
	}
	return nil
}

func (m *PusherManager) push(ctx context.Context, topic, key string, message any, keyed bool) error {
	if ctx == nil {
		return errors.New("kafka push context is nil")
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal kafka message for topic %q: %w", topic, err)
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return ErrPusherManagerClosed
	}
	producer, exists := m.producers[topic]
	if !exists {
		return fmt.Errorf("kafka producer for topic %q is not configured", topic)
	}
	if keyed {
		if err := producer.KPush(ctx, key, string(payload)); err != nil {
			return fmt.Errorf("push keyed kafka message to topic %q: %w", topic, err)
		}
		return nil
	}
	if err := producer.Push(ctx, string(payload)); err != nil {
		return fmt.Errorf("push kafka message to topic %q: %w", topic, err)
	}
	return nil
}

func (m *PusherManager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	return m.closeCreatedProducers()
}

func (m *PusherManager) closeCreatedProducers() error {
	var closeErrors []error
	for topic, producer := range m.producers {
		if err := producer.Close(); err != nil {
			closeErrors = append(closeErrors, fmt.Errorf("close kafka producer for topic %q: %w", topic, err))
		}
	}
	return errors.Join(closeErrors...)
}
