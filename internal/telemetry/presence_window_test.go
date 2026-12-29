package telemetry

import (
	"testing"
	"time"
)

func TestPresenceWindowFollowsSource(t *testing.T) {
	p := NewPresence(time.Minute)
	now := time.Now()
	p.now = func() time.Time { return now }
	window := time.Hour
	p.SetWindowSource(func() time.Duration { return window })
	p.Touch()
	now = now.Add(10 * time.Minute)
	if !p.Active() {
		t.Fatal("saved window of 1h should keep the viewer active")
	}
	window = time.Minute
	if p.Active() {
		t.Fatal("shorter saved window should apply without a restart")
	}
}
