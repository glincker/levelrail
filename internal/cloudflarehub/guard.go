package cloudflarehub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

// Fallbacks used until the API layer applies the runtime settings; they mirror the setting defaults.
const (
	defaultGuardBudget   = 600
	defaultGuardFanout   = 4
	defaultGuardFailures = 5
	defaultGuardCooldown = 30 * time.Second
	guardWindow          = 5 * time.Minute
	guardMaxRetries      = 2
	guardJitterDivisor   = 4
)

// ErrCircuitOpen is returned without calling Cloudflare while repeated upstream failures hold the breaker open.
var ErrCircuitOpen = fmt.Errorf("%w: too many recent failures, retrying shortly", ErrUnreachable)

// GuardConfig is the live tuning of the shared request guard.
type GuardConfig struct {
	BudgetPer5m     int
	Fanout          int
	BreakerFailures int
	BreakerCooldown time.Duration
}

var (
	guardCfg atomic.Pointer[GuardConfig]
	guards   sync.Map
)

// SetGuardConfig applies runtime settings; zero fields keep the fallback.
func SetGuardConfig(c GuardConfig) { guardCfg.Store(&c) }

func currentGuardConfig() GuardConfig {
	// ref: 065ed7ac8118
	c := GuardConfig{BudgetPer5m: defaultGuardBudget, Fanout: defaultGuardFanout, BreakerFailures: defaultGuardFailures, BreakerCooldown: defaultGuardCooldown}
	if p := guardCfg.Load(); p != nil {
		if p.BudgetPer5m > 0 {
			c.BudgetPer5m = p.BudgetPer5m
		}
		if p.Fanout > 0 {
			c.Fanout = p.Fanout
		}
		if p.BreakerFailures > 0 {
			c.BreakerFailures = p.BreakerFailures
		}
		if p.BreakerCooldown > 0 {
			c.BreakerCooldown = p.BreakerCooldown
		}
	}
	return c
}

// FanoutLimit is how many per-zone calls one fan-out may run at once.
func FanoutLimit() int { return currentGuardConfig().Fanout }

// ForEachLimited runs fn for every index with at most FanoutLimit calls in flight; it never fails early.
func ForEachLimited(ctx context.Context, n int, fn func(ctx context.Context, i int)) {
	var g errgroup.Group
	g.SetLimit(FanoutLimit())
	for i := range n {
		g.Go(func() error {
			release, err := AcquireFanout(ctx)
			if err != nil {
				return nil
			}
			defer release()
			fn(ctx, i)
			return nil
		})
	}
	_ = g.Wait()
}

// guardState is the shared budget and breaker of one account token.
type guardState struct {
	mu          sync.Mutex
	tokens      float64
	last        time.Time
	pausedUntil time.Time
	fails       int
	openUntil   time.Time
	probing     bool
}

func guardFor(token string) *guardState {
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:8])
	if g, ok := guards.Load(key); ok {
		return g.(*guardState)
	}
	g, _ := guards.LoadOrStore(key, &guardState{})
	return g.(*guardState)
}

// admit takes one request from the budget, waiting for a refill when empty, or refuses while the breaker is open.
func (g *guardState) admit(ctx context.Context, cfg GuardConfig, sleep func(time.Duration)) error {
	g.mu.Lock()
	now := time.Now()
	if !g.openUntil.IsZero() {
		if now.Before(g.openUntil) || g.probing {
			g.mu.Unlock()
			return ErrCircuitOpen
		}
		g.probing = true
	}
	g.mu.Unlock()
	for {
		wait, err := g.take(cfg)
		if err != nil || wait == 0 {
			return err
		}
		sleep(wait)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// take returns zero when a token was taken, otherwise how long to wait for one.
func (g *guardState) take(cfg GuardConfig) (time.Duration, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	budget := float64(cfg.BudgetPer5m)
	rate := budget / guardWindow.Seconds()
	if g.last.IsZero() {
		g.tokens = budget
	} else {
		g.tokens = min(budget, g.tokens+now.Sub(g.last).Seconds()*rate)
	}
	g.last = now
	var wait time.Duration
	switch {
	case now.Before(g.pausedUntil):
		wait = g.pausedUntil.Sub(now)
	case g.tokens >= 1:
		g.tokens--
		return 0, nil
	default:
		wait = time.Duration((1 - g.tokens) / rate * float64(time.Second))
	}
	if wait > retryAfterCeiling {
		return 0, ErrRateLimited
	}
	return max(wait, time.Millisecond), nil
}

// pause holds every caller of this token back after a 429.
func (g *guardState) pause(d time.Duration) time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pausedUntil = time.Now().Add(d)
	return g.pausedUntil
}

// resume lifts our own pause once the retrying caller has slept it out, unless a later 429 extended it.
func (g *guardState) resume(until time.Time) {
	g.mu.Lock()
	if g.pausedUntil.Equal(until) {
		g.pausedUntil = time.Time{}
	}
	g.mu.Unlock()
}

func upstreamFailure(err error) bool {
	var api *APIError
	return errors.Is(err, ErrUnreachable) || errors.Is(err, ErrRateLimited) || (errors.As(err, &api) && api.Status >= 500)
}

// record feeds one outcome to the breaker; client errors prove the upstream is alive.
// A call the caller cancelled says nothing about Cloudflare, so it only releases a probe.
func (g *guardState) record(ctx context.Context, cfg GuardConfig, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if errors.Is(err, ErrCircuitOpen) {
		return
	}
	if ctx.Err() != nil {
		g.probing = false
		return
	}
	if !upstreamFailure(err) {
		g.fails, g.openUntil, g.probing = 0, time.Time{}, false
		return
	}
	g.fails++
	if g.fails >= cfg.BreakerFailures || g.probing {
		g.openUntil = time.Now().Add(cfg.BreakerCooldown)
		g.probing = false
	}
}

// backoff doubles the wait Cloudflare asked for on every retry and adds jitter so callers do not retry in step.
func backoff(wait time.Duration, attempt int) time.Duration {
	d := min(wait<<attempt, retryAfterCeiling)
	return d + time.Duration(rand.Int64N(int64(d)/guardJitterDivisor+1)) //nolint:gosec,forbidigo // retry jitter needs no secure randomness
}

func (c *Console) sleeper(ctx context.Context) func(time.Duration) {
	if c.sleep != nil {
		return c.sleep
	}
	return func(d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
}
