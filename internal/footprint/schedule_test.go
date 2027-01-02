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

func TestScheduleSurvivesPanickingTick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var runs atomic.Int32
	again := make(chan struct{})
	ScheduleNow(ctx, "schedule-panic-test", 5*time.Millisecond, nil, func(context.Context) error {
		switch runs.Add(1) {
		case 1:
			panic("boom")
		case 2:
			close(again)
		}
		return nil
	})
	select {
	case <-again:
	case <-time.After(5 * time.Second):
		t.Fatal("loop stopped after a panic")
	}
}

func TestAfterSurvivesPanickingRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ran := make(chan struct{}, 2)
	var runs atomic.Int32
	After(ctx, time.Millisecond, time.Millisecond, func(context.Context) {
		if runs.Add(1) == 1 {
			panic("boom")
		}
		select {
		case ran <- struct{}{}:
		default:
		}
	})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the timer was not armed again after a panic")
	}
}
