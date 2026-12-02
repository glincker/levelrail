package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// StepSoak watches the new release after it first answered healthy.
const StepSoak = "soak"

// DefaultSoakInterval is how often the soak asks the health source.
const DefaultSoakInterval = 5 * time.Second

// ErrSoakFailed marks a release that was healthy at first and failed inside the soak window.
var ErrSoakFailed = errors.New("new release became unhealthy during the soak window")

// soak asks probe every interval until window passes. It returns an error on
// the first failed probe, so the caller can take the normal rollback path.
func soak(ctx context.Context, window, interval time.Duration, probe func(context.Context) error) (string, error) {
	if interval <= 0 {
		interval = DefaultSoakInterval
	}
	timer := time.NewTimer(window)
	defer timer.Stop()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	checks := 0
	for {
		select {
		case <-ctx.Done():
			return "", context.Cause(ctx)
		case <-timer.C:
			return fmt.Sprintf("healthy for %s (%d checks)", window, checks), nil
		case <-tick.C:
			checks++
			if err := probe(ctx); err != nil {
				return "", fmt.Errorf("%w: check %d: %w", ErrSoakFailed, checks, err)
			}
		}
	}
}
