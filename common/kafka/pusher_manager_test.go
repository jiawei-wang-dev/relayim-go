package kafka_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/kafka"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
)

type fakeProducer struct {
	pushErr  error
	closeErr error
	closed   int
	payload  string
	key      string
}

func (p *fakeProducer) Push(_ context.Context, payload string) error {
	p.payload = payload
	return p.pushErr
}

func (p *fakeProducer) KPush(_ context.Context, key, payload string) error {
	p.key = key
	p.payload = payload
	return p.pushErr
}

func (p *fakeProducer) Close() error {
	p.closed++
	return p.closeErr
}

func TestPusherManagerRejectsInvalidConfiguration(t *testing.T) {
	_, err := kafka.NewPusherManager(kafka.Config{Topics: []string{"events"}})
	testutil.Error(t, err)
	if !strings.Contains(err.Error(), "brokers") {
		t.Fatalf("error lacks configuration detail: %v", err)
	}
}

func TestPusherManagerInitializationFailureClosesCreatedProducers(t *testing.T) {
	first := &fakeProducer{}
	factoryErr := errors.New("producer setup failed")
	manager, err := kafka.NewPusherManagerWithFactory(
		kafka.Config{Brokers: []string{"127.0.0.1:9092"}, Topics: []string{"first", "second"}},
		func(_ []string, topic string) (kafka.Producer, error) {
			if topic == "first" {
				return first, nil
			}
			return nil, factoryErr
		},
	)
	if manager != nil {
		t.Fatal("manager must be nil after initialization failure")
	}
	if !errors.Is(err, factoryErr) {
		t.Fatalf("initialization error does not wrap factory error: %v", err)
	}
	testutil.Equal(t, 1, first.closed)
}

func TestPusherManagerReturnsPublishAndCloseErrors(t *testing.T) {
	pushErr := errors.New("broker unavailable")
	closeErr := errors.New("flush failed")
	producer := &fakeProducer{pushErr: pushErr, closeErr: closeErr}
	manager, err := kafka.NewPusherManagerWithFactory(
		kafka.Config{Brokers: []string{"127.0.0.1:9092"}, Topics: []string{"events"}},
		func([]string, string) (kafka.Producer, error) { return producer, nil },
	)
	testutil.NoError(t, err)

	err = manager.KPush(context.Background(), "events", "session-1", struct {
		Name string `json:"name"`
	}{Name: "relayim"})
	if !errors.Is(err, pushErr) {
		t.Fatalf("push error was not returned: %v", err)
	}
	testutil.Equal(t, "session-1", producer.key)

	err = manager.Close()
	if !errors.Is(err, closeErr) {
		t.Fatalf("close error was not returned: %v", err)
	}
	testutil.NoError(t, manager.Close())
	testutil.Equal(t, 1, producer.closed)

	err = manager.Push(context.Background(), "events", "after-close")
	if !errors.Is(err, kafka.ErrPusherManagerClosed) {
		t.Fatalf("push after close returned %v", err)
	}
}

func TestKPushBytesDoesNotDoubleEncodeJSON(t *testing.T) {
	producer := &fakeProducer{}
	manager, err := kafka.NewPusherManagerWithFactory(
		kafka.Config{Brokers: []string{"127.0.0.1:9092"}, Topics: []string{"message-topic"}},
		func([]string, string) (kafka.Producer, error) { return producer, nil },
	)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = manager.Close() })
	testutil.NoError(t, manager.KPushBytes(context.Background(), "message-topic", "session-9", []byte(`{"eventId":"event-1"}`)))
	testutil.Equal(t, "session-9", producer.key)
	testutil.Equal(t, `{"eventId":"event-1"}`, producer.payload)
	if err = manager.KPushBytes(context.Background(), "message-topic", "session-9", []byte(`not-json`)); err == nil {
		t.Fatal("invalid canonical payload was accepted")
	}
}
