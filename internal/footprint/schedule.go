package footprint

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Schedule is Every without a parked goroutine: it returns at once and each tick runs from a runtime timer until ctx ends.
func Schedule(ctx context.Context, name string, interval time.Duration, logger *slog.Logger, tick func(context.Context) error) {
	// ref: edbb7dd2c6fe
	schedule(ctx, name, interval, interval+jitter(interval), logger, tick)
}

// ScheduleNow is Schedule with the first tick run straight away.
func ScheduleNow(ctx context.Context, name string, interval time.Duration, logger *slog.Logger, tick func(context.Context) error) {
	schedule(ctx, name, interval, 0, logger, tick)
}

func schedule(ctx context.Context, name string, interval, first time.Duration, logger *slog.Logger, tick func(context.Context) error) {
	l := Track(name, interval)
	context.AfterFunc(ctx, l.Active())
	After(ctx, first, interval, func(ctx context.Context) {
		defer Stream(ctx, "loop:"+name)()
		start := time.Now()
		err := safeTick(ctx, name, tick)
		l.Observe(start, err)
		if err != nil && logger != nil {
			logger.Warn(name+": tick failed", slog.String("error", err.Error()))
		}
	})
}

// safeTick turns a panic into the tick's error, so the loop records it and keeps running.
func safeTick(ctx context.Context, name string, tick func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Default().Error("background loop panicked", slog.String("loop", name), slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return tick(ctx)
}

// After runs fn after first and then interval after each run ends, so runs never overlap. It is not listed in Loops.
func After(ctx context.Context, first, interval time.Duration, fn func(context.Context)) {
	// A zero or negative interval would re-arm at once and spin.
	if interval <= 0 {
		interval = time.Minute
	}
	AfterVar(ctx, first, func(context.Context) time.Duration { return interval }, fn)
}

// AfterVar is After with the gap read again after each run, so a live setting applies without a restart. A gap of zero or less waits a minute.
func AfterVar(ctx context.Context, first time.Duration, next func(context.Context) time.Duration, fn func(context.Context)) {
	var mu sync.Mutex
	var timer *time.Timer
	var run func()
	arm := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() == nil {
			timer = time.AfterFunc(d, run)
		}
	}
	run = func() {
		if ctx.Err() != nil {
			return
		}
		func() {
			// A panic must not stop the timer from being armed again.
			defer func() {
				if r := recover(); r != nil {
					slog.Default().Error("background worker panicked", slog.String("worker", "timer"), slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
				}
			}()
			fn(ctx)
		}()
		d := next(ctx)
		if d <= 0 {
			d = time.Minute
		}
		arm(d)
	}
	context.AfterFunc(ctx, func() {
		mu.Lock()
		defer mu.Unlock()
		if timer != nil {
			timer.Stop()
		}
	})
	arm(first)
}
