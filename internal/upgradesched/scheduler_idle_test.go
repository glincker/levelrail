package upgradesched

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type busyFake struct {
	*fakeHost
	reason string
}

func (b *busyFake) Busy(context.Context) string { return b.reason }

func TestWhenIdleWaitsThenStartsOrGivesUp(t *testing.T) {
	const wait = time.Hour
	tests := []struct {
		name        string
		freeAfter   time.Duration
		wantApplied int
		wantState   string
	}{
		{"starts once the work is done", 10 * time.Minute, 1, store.UpgradeScheduleRunning},
		{"gives up when the wait runs out", 2 * time.Hour, 0, store.UpgradeScheduleMissed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			s := h.sched()
			busy := &busyFake{fakeHost: h.host, reason: "work is running (1 restore)"}
			s.Host = busy
			if _, err := s.Schedule(context.Background(), Request{Target: "v0.5.1", WhenIdle: true, WaitLimit: wait, Actor: "root"}); err != nil {
				t.Fatal(err)
			}
			h.tick(s)
			if len(h.host.applied) != 0 {
				t.Fatalf("started over work that began after the preflight: %v", h.host.applied)
			}
			h.now = h.now.Add(tt.freeAfter)
			busy.reason = ""
			h.tick(s)
			got := h.latestRow()
			if len(h.host.applied) != tt.wantApplied || got.State != tt.wantState {
				t.Fatalf("applied = %v, state = %s (%s)", h.host.applied, got.State, got.LastReason)
			}
			if tt.wantState == store.UpgradeScheduleMissed && !strings.Contains(got.LastReason, "1 restore") {
				t.Fatalf("the reason must say what held it: %q", got.LastReason)
			}
		})
	}
}
