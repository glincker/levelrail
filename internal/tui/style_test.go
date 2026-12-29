package tui

import (
	"testing"
	"time"
)

func TestSizeAndAgeFormat(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ got, want string }{
		{humanBytes(512), "512 B"},
		{humanBytes(1536 * 1024), "1.5 MiB"},
		{age(now, time.Time{}), "-"},
		{age(now, now.Add(time.Minute)), "now"},
		{age(now, now.Add(-90*time.Second)), "1m"},
		{age(now, now.Add(-72*time.Hour)), "3d"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}
