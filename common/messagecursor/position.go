package messagecursor

import (
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"time"
)

// After compares the same (created_time, message_id) position used by History.
// SQL stores created_time at millisecond precision, so callers from Kafka and
// MySQL are normalized before the message ID tie-breaker is applied.
func After(candidateTime time.Time, candidateID int64, currentTime time.Time, currentID int64) bool {
	candidateTime = event.MessageTime(candidateTime)
	currentTime = event.MessageTime(currentTime)
	return candidateTime.After(currentTime) || (candidateTime.Equal(currentTime) && candidateID > currentID)
}

func AtOrBefore(messageTime time.Time, messageID int64, cursorTime time.Time, cursorID int64) bool {
	return !After(messageTime, messageID, cursorTime, cursorID)
}
