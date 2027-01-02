package wakeahead

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var now = time.Date(2026, 3, 20, 6, 0, 0, 0, time.UTC)

func on() Config {
	c := DefaultConfig()
	c.Enabled = true
	return c
}

// daily returns one 09:00 visit for each of the n days before now.
func daily(n int) History {
	h := History{From: now.AddDate(0, 0, -n-1)}
	for i := 1; i <= n; i++ {
		h.Visits = append(h.Visits, now.AddDate(0, 0, -i).Add(3*time.Hour))
	}
	return h
}

func TestNext(t *testing.T) {
	p, ok := Next(daily(10), now, on())
	want := now.Add(3 * time.Hour)
	if !ok || p.Repeat != RepeatDaily || !p.Start.Equal(want) || !p.WakeAt.Equal(want.Add(-2*time.Minute)) {
		t.Fatalf("got %+v ok=%v", p, ok)
	}
	if p.Due(now) || !p.Due(p.WakeAt) {
		t.Errorf("due is wrong for %+v", p)
	}
}

func TestNextRefuses(t *testing.T) {
	scattered := daily(10)
	for i := range scattered.Visits {
		scattered.Visits[i] = scattered.Visits[i].Add(time.Duration(i) * 97 * time.Minute)
	}
	for name, tc := range map[string]struct {
		h History
		c Config
	}{
		"off by default":     {daily(10), DefaultConfig()},
		"too little history": {daily(5), on()},
		"no record start":    {History{Visits: daily(10).Visits}, on()},
		"no repeat":          {scattered, on()},
	} {
		if p, ok := Next(tc.h, now, tc.c); ok {
			t.Errorf("%s: planned %+v", name, p)
		}
	}
}

func TestNextWeekly(t *testing.T) {
	h := History{From: now.AddDate(0, 0, -50)}
	for i := 1; i <= 6; i++ {
		h.Visits = append(h.Visits, now.AddDate(0, 0, -7*i).Add(3*time.Hour))
	}
	p, ok := Next(h, now, on())
	if !ok || p.Repeat != RepeatWeekly || !p.Start.Equal(now.Add(3*time.Hour)) {
		t.Fatalf("got %+v ok=%v", p, ok)
	}
}

func TestMeasure(t *testing.T) {
	p := Plan{WakeAt: now, Start: now.Add(2 * time.Minute), End: now.Add(32 * time.Minute)}
	ready := now.Add(10 * time.Second)
	for name, tc := range map[string]struct {
		visits []time.Time
		at     time.Time
		want   string
	}{
		"hit":     {[]time.Time{now.Add(5 * time.Minute)}, p.End, ResultHit},
		"early":   {[]time.Time{now.Add(-time.Minute)}, p.End, ResultEarly},
		"pending": {nil, now.Add(time.Minute), ResultPending},
		"unused":  {nil, p.End.Add(time.Second), ResultUnused},
	} {
		if got := Measure(p, ready, tc.visits, tc.at).Result; got != tc.want {
			t.Errorf("%s: got %s want %s", name, got, tc.want)
		}
	}
}

func TestPaused(t *testing.T) {
	miss := Outcome{Plan: Plan{End: now}, Result: ResultUnused}
	three := []Outcome{miss, miss, miss}
	if !Paused(three, now.Add(time.Hour), on()) {
		t.Error("three misses should pause")
	}
	if Paused(three, now.Add(8*24*time.Hour), on()) {
		t.Error("cooldown should end the pause")
	}
	if Paused(append(three, Outcome{Result: ResultHit}), now, on()) {
		t.Error("a hit should end the pause")
	}
}

func TestVisitsFromEvents(t *testing.T) {
	woke := func(reason, source string) store.SleepEvent {
		return store.SleepEvent{Kind: store.SleepEventWoke, Reason: reason, TriggerSource: source, At: now}
	}
	got := VisitsFromEvents([]store.SleepEvent{
		woke(store.SleepReasonRequest, ""), woke(store.SleepReasonPort, ""),
		woke(store.SleepReasonRequest, "bot"), woke(store.SleepReasonManual, ""),
	})
	if len(got) != 2 {
		t.Errorf("got %d visits, want 2", len(got))
	}
}
