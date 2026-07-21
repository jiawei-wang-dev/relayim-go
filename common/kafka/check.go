package kafka

import (
	"context"
	"errors"
	"fmt"
	"strings"

	kafkago "github.com/segmentio/kafka-go"
)

func CheckTopic(ctx context.Context, brokers []string, topic string) error {
	if ctx == nil || len(brokers) == 0 || strings.TrimSpace(topic) == "" {
		return errors.New("Kafka topic check configuration is invalid")
	}
	var failures []error
	for _, broker := range brokers {
		connection, err := kafkago.DialLeader(ctx, "tcp", broker, topic, 0)
		if err == nil {
			return connection.Close()
		}
		failures = append(failures, fmt.Errorf("broker %s: %w", broker, err))
	}
	return fmt.Errorf("Kafka topic %q is unavailable: %w", topic, errors.Join(failures...))
}
