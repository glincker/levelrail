package hostpatch

import (
	"testing"
	"time"
)

func TestWindowKey(t *testing.T) {
	sunday := []time.Weekday{time.Sunday}
	at := func(day, hour int) time.Time { return time.Date(2026, 1, day, hour, 30, 0, 0, time.UTC) } // 4 Jan 2026 is a Sunday
	for _, tc := range []struct {
		name string
		now  time.Time
		want string
	}{
		{"inside", at(4, 23), "2026-01-04T23"},
		{"past midnight keeps the same key", at(5, 0), "2026-01-04T23"},
		{"after the window", at(5, 2), ""},
		{"wrong day", at(6, 23), ""},
	} {
		got, ok := WindowKey(tc.now, time.UTC, sunday, 23, 2)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: got %q %v", tc.name, got, ok)
		}
	}
}
