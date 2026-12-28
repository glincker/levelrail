package api

import (
	"context"
	"time"
)

const (
	envMobilePairDecideTimeout     = "APP_MOBILE_PAIR_DECIDE_TIMEOUT"
	defaultMobilePairDecideTimeout = 5 * time.Second
)

// decideWithin returns decide's answer, or the zero value once timeout passes, even
// when decide ignores its context.
func decideWithin[T any](ctx context.Context, timeout time.Duration, decide func(context.Context) T) T {
	// ref: 707f46201d98
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := make(chan T, 1)
	go func() { out <- decide(ctx) }()
	select {
	case v := <-out:
		return v
	case <-ctx.Done():
		var none T
		return none
	}
}
