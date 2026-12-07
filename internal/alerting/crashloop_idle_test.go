package alerting

import (
	"testing"
	"time"
)

func TestRestartTracker_SleepWakeIsNotARestart(t *testing.T) {
	tr := NewRestartTracker()
	now := time.Now()
	for i := range 5 {
		tr.Observe("service:web", "web-0123abcd", now.Add(time.Duration(i)*time.Second))
		tr.Forget("web-0123abcd")
	}
	if got := tr.CountSince("service:web", now.Add(-time.Minute)); got != 0 {
		t.Fatalf("restarts after sleep cycles = %d, want 0", got)
	}
	tr.Observe("service:web", "web-0123abcd", now)
	tr.Observe("service:web", "web-0123abcd", now.Add(time.Second))
	if got := tr.CountSince("service:web", now.Add(-time.Minute)); got != 1 {
		t.Fatalf("crash restarts after a wake = %d, want 1", got)
	}
}
