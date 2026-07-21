// Package offline owns durable message and notification persistence boundaries.
// Phase 6 exposes the real MessageStoreConsumer here; phase 7 adds the Offline
// API, hot cache, notification consumer, and Canal supervision.
package offline

import (
	"time"

	"github.com/jiawei-wang-dev/relayim-go/service/message"
)

type MessageStoreConsumer = message.Consumer

func NewMessageStoreConsumer(reader message.KafkaMessageReader, handler *message.StoreHandler, minBackoff, maxBackoff time.Duration) (*MessageStoreConsumer, error) {
	return message.NewConsumer(reader, handler, minBackoff, maxBackoff)
}
