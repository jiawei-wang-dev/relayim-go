package messagecursor_test

import (
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/messagecursor"
)

func TestPositionComparisonUsesTimeThenMessageID(t *testing.T) {
	now := time.Date(2026, 8, 18, 1, 2, 3, 456000000, time.UTC)
	if !messagecursor.After(now, 11, now, 10) || messagecursor.After(now, 9, now, 10) {
		t.Fatal("same-millisecond message ID tie-breaker is incorrect")
	}
	if !messagecursor.After(now.Add(time.Millisecond), 1, now, 99) {
		t.Fatal("created time did not take precedence")
	}
	if !messagecursor.AtOrBefore(now, 10, now, 10) || !messagecursor.AtOrBefore(now, 9, now, 10) {
		t.Fatal("cursor inclusion comparison is incorrect")
	}
}

func TestPositionUsesCanonicalSQLTimeForLegacyEvents(t *testing.T) {
	raw := time.Date(2026, 11, 16, 0, 0, 0, 123800000, time.UTC)
	stored := time.Date(2026, 11, 16, 0, 0, 0, 124000000, time.UTC)
	if !messagecursor.After(raw, 11, stored, 10) || messagecursor.After(raw, 9, stored, 10) {
		t.Fatal("legacy event did not share the SQL millisecond tie-breaker")
	}
}
