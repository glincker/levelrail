package providerpool

import (
	"context"
	"log/slog"
	"time"
)

// idlePoll is how often a turned-off loop looks at the interval setting again.
const idlePoll = 30 * time.Second

// Refresher re-lists every pool account on the interval setting. Failures and
// provider rate limits only skip that account for this round.
type Refresher struct {
	Inv      *Inventory
	Accounts func(ctx context.Context) ([]string, error)
	Logger   *slog.Logger
}

// RunOnce refreshes each account once and returns how many succeeded.
func (r *Refresher) RunOnce(ctx context.Context) int {
	// ref: ae56616e644d
	ids, err := r.Accounts(ctx)
	if err != nil {
		r.warn("provider pool: list accounts failed", "", err)
		return 0
	}
	ok := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if _, err := r.Inv.List(ctx, id, true); err != nil {
			r.warn("provider pool: refresh skipped", id, err)
			continue
		}
		ok++
	}
	return ok
}

// Run blocks until ctx ends. An interval of zero keeps the loop idle.
func (r *Refresher) Run(ctx context.Context) {
	for {
		wait := dur(ctx, r.Inv.set.Interval)
		if wait <= 0 {
			wait = idlePoll
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		if dur(ctx, r.Inv.set.Interval) > 0 {
			r.RunOnce(ctx)
		}
	}
}

func (r *Refresher) warn(msg, account string, err error) {
	if r.Logger != nil {
		r.Logger.Warn(msg, slog.String("account", account), slog.String("error", err.Error()))
	}
}
