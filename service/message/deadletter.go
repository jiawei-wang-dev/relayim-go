package message

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/service/model"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type IDGenerator interface{ NextID() int64 }

type DeadLetterRecorder interface {
	Record(context.Context, DeadLetter) error
}

type DeadLetter struct {
	Source, Topic, Group, EventID, EventType, ErrorCode, ErrorMessage string
	EventVersion, RetryCount                                          int
	Payload                                                           []byte
}

type SQLDeadLetterRecorder struct {
	store *model.Store
	ids   IDGenerator
	now   func() time.Time
}

func NewSQLDeadLetterRecorder(store *model.Store, ids IDGenerator) (*SQLDeadLetterRecorder, error) {
	if store == nil || ids == nil {
		return nil, errors.New("dead-letter recorder dependencies are required")
	}
	return &SQLDeadLetterRecorder{store: store, ids: ids, now: time.Now}, nil
}

func (r *SQLDeadLetterRecorder) Record(ctx context.Context, entry DeadLetter) error {
	digest := sha256.Sum256(entry.Payload)
	eventType := entry.EventType
	if eventType == "" {
		eventType = event.MessageEventType
	}
	version := entry.EventVersion
	if version < 1 {
		version = event.MessageEventVersion
	}
	return r.store.InsertDeadLetter(ctx, &generated.DeadLetterEvent{Id: r.ids.NextID(), Source: entry.Source, Topic: entry.Topic, ConsumerGroup: entry.Group, EventId: sql.NullString{String: entry.EventID, Valid: entry.EventID != ""}, EventType: eventType, EventVersion: int64(version), PayloadDigest: hex.EncodeToString(digest[:]), ErrorCode: entry.ErrorCode, ErrorMessage: entry.ErrorMessage, RetryCount: int64(entry.RetryCount), CreatedTime: r.now().UTC()})
}
