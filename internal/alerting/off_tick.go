package alerting

import (
	"context"
	"log/slog"
	"time"
)

// OffTick wraps a SetOnFiring hook so it runs on one background worker until
// ctx ends. A full queue drops the call, so alerting is never blocked.
func OffTick(ctx context.Context, queue int, timeout func(context.Context) time.Duration, fn func(context.Context, Rule), logger *slog.Logger) func(context.Context, Rule) {
	// ref: 566ed5078d30
	if logger == nil {
		logger = slog.Default()
	}
	pending := make(chan Rule, queue)
	run := func(r Rule) {
		defer func() {
			if p := recover(); p != nil {
				logger.Error("alerting: firing hook panicked", slog.String("rule_id", r.ID), slog.Any("panic", p))
			}
		}()
		c, cancel := context.WithTimeout(ctx, timeout(ctx))
		defer cancel()
		fn(c, r)
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case r := <-pending:
				run(r)
			}
		}
	}()
	return func(_ context.Context, r Rule) {
		select {
		case pending <- r:
		default:
			logger.Warn("alerting: firing hook queue is full, dropped", slog.String("rule_id", r.ID))
		}
	}
}
