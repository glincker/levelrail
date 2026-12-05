package footprint

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestScheduleTicksWithoutParkedGoroutine(t *testing.T) {
	idle, cancelIdle := context.WithCancel(context.Background())
	defer cancelIdle()
	before := runtime.NumGoroutine()
	Schedule(idle, "schedule-idle-test", time.Hour, nil, func(context.Context) error { return nil })
	if n := runtime.NumGoroutine(); n > before {
		t.Fatalf("goroutines grew %d -> %d", before, n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var runs atomic.Int64
	ScheduleNow(ctx, "schedule-test", 5*time.Millisecond, nil, func(context.Context) error { runs.Add(1); return nil })
	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if runs.Load() < 3 {
		t.Fatalf("runs = %d", runs.Load())
	}
	cancel()
	time.Sleep(50 * time.Millisecond)
	stopped := runs.Load()
	time.Sleep(50 * time.Millisecond)
	if runs.Load() != stopped {
		t.Fatal("ticks continued after cancel")
	}
}
