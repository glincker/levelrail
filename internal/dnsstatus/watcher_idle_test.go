package dnsstatus

import (
	"testing"
	"time"
)

func TestWatcher_NextWaitIdlesWhenNothingPending(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w := NewWatcher(WatchConfig{Now: func() time.Time { return now }})
	if _, ok := w.nextWait(); ok {
		t.Fatal("empty watcher must not arm a timer")
	}
	w.entries["stopped"] = WatchEntry{State: WatchStalled, Stopped: true}
	if _, ok := w.nextWait(); ok {
		t.Fatal("stopped entries must not arm a timer")
	}
	w.entries["live"] = WatchEntry{State: WatchLive, LastChecked: now}
	if d, ok := w.nextWait(); !ok || d != watchLiveRetention {
		t.Fatalf("live entry: wait = %v, %v", d, ok)
	}
	w.entries["due"] = WatchEntry{State: WatchWaitingDNS, NextCheck: now}
	if d, ok := w.nextWait(); !ok || d != watchScanEvery {
		t.Fatalf("due entry: wait = %v, %v", d, ok)
	}
}
