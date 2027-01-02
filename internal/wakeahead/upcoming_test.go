package wakeahead

import (
	"testing"
	"time"
)

func TestUpcoming(t *testing.T) {
	c := DefaultConfig()
	now := time.Date(2026, 3, 20, 6, 0, 0, 0, time.UTC)
	h := History{From: now.AddDate(0, 0, -43)}
	for d := 1; d <= 42; d++ {
		day := now.AddDate(0, 0, -d)
		h.Visits = append(h.Visits, day.Add(3*time.Hour), day.Add(8*time.Hour))
	}
	got := Upcoming(h, now, c)
	if len(got) != 2 {
		t.Fatalf("plans = %+v, want 2", got)
	}
	for i, hour := range []int{9, 14} {
		want := time.Date(2026, 3, 20, hour, 0, 0, 0, time.UTC)
		if !got[i].Start.Equal(want) || got[i].Repeat != RepeatDaily || !got[i].WakeAt.Equal(want.Add(-c.Lead)) {
			t.Errorf("plan %d = %+v, want daily at %s", i, got[i], want)
		}
	}
	h.From = now.AddDate(0, 0, -2)
	if got := Upcoming(h, now, c); len(got) != 0 {
		t.Errorf("thin history = %+v, want none", got)
	}
}
