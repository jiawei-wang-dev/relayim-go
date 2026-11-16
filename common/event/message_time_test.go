package event_test

import (
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"testing"
	"time"
)

func TestMessageTimeMatchesMillisecondSQLPrecision(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"2026-11-16T00:00:00.123499Z", "2026-11-16T00:00:00.123Z"},
		{"2026-11-16T00:00:00.123500Z", "2026-11-16T00:00:00.124Z"},
		{"2026-11-16T00:00:00.123800Z", "2026-11-16T00:00:00.124Z"},
		{"2026-11-16T00:00:00.999800Z", "2026-11-16T00:00:01Z"},
		{"2026-11-16T11:00:00.123800+11:00", "2026-11-16T00:00:00.124Z"},
	} {
		value, _ := time.Parse(time.RFC3339Nano, test.input)
		got := event.MessageTime(value)
		if got.Format(time.RFC3339Nano) != test.want || !event.MessageTime(got).Equal(got) {
			t.Fatalf("%s => %s want %s", test.input, got, test.want)
		}
	}
}
