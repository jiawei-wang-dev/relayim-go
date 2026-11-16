package event

import "time"

// MessageTime is the precision of message.created_time (DATETIME(3)). Apply it
// before reserving/publishing new IM identities, not just when writing SQL.
// Round matches the historical MySQL default, including second boundaries.
func MessageTime(value time.Time) time.Time { return value.UTC().Round(time.Millisecond) }
