package api

import (
	"testing"
	"time"
)

func TestNextScheduledRun(t *testing.T) {
	after := time.Date(2026, 8, 15, 4, 0, 0, 0, time.UTC)
	got := nextScheduledRun([]string{"0 3 * * *", "30 5 * * *", "bad"}, after)
	want := time.Date(2026, 8, 15, 5, 30, 0, 0, time.UTC)
	if got == nil || !got.Equal(want) {
		t.Fatalf("next = %v, want %v", got, want)
	}
	if nextScheduledRun(nil, after) != nil {
		t.Fatal("no schedule must have no next run")
	}
}
