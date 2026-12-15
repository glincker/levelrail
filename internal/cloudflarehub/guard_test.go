package cloudflarehub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func guardServer(t *testing.T, h http.HandlerFunc) *Console {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewConsole("tok-" + t.Name()).WithBase(srv.URL).WithSleep(func(time.Duration) {})
}

func TestGuardHonorsRetryAfterThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	var waits []time.Duration
	c := guardServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = fmt.Fprint(w, `{"success":true,"result":{}}`)
	})
	c.WithSleep(func(d time.Duration) { waits = append(waits, d) })
	if err := c.Do(context.Background(), http.MethodGet, "/zones/x", nil, nil, nil); err != nil {
		t.Fatalf("one 429 must be retried: %v", err)
	}
	if len(waits) == 0 || waits[0] < 2*time.Second || waits[0] > 3*time.Second {
		t.Fatalf("wait must follow Retry-After plus jitter: %v", waits)
	}
}

func TestGuardBreakerOpensAfterRepeatedFailures(t *testing.T) {
	SetGuardConfig(GuardConfig{BreakerFailures: 2, BreakerCooldown: time.Minute})
	t.Cleanup(func() { SetGuardConfig(GuardConfig{}) })
	var calls atomic.Int32
	c := guardServer(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})
	for range 2 {
		_ = c.Do(context.Background(), http.MethodGet, "/zones/x", nil, nil, nil)
	}
	before := calls.Load()
	err := c.Do(context.Background(), http.MethodGet, "/zones/x", nil, nil, nil)
	if !errors.Is(err, ErrCircuitOpen) || !errors.Is(err, ErrUnreachable) || calls.Load() != before {
		t.Fatalf("open breaker must refuse without calling upstream: %v calls %d->%d", err, before, calls.Load())
	}
}

func TestGuardCancelledCallsDoNotOpenBreaker(t *testing.T) {
	SetGuardConfig(GuardConfig{BreakerFailures: 2, BreakerCooldown: time.Minute})
	t.Cleanup(func() { SetGuardConfig(GuardConfig{}) })
	c := guardServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{"success":true,"result":{}}`) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 3 {
		_ = c.Do(ctx, http.MethodGet, "/zones/x", nil, nil, nil)
	}
	if err := c.Do(context.Background(), http.MethodGet, "/zones/x", nil, nil, nil); err != nil {
		t.Fatalf("a request the caller cancelled must not count against Cloudflare: %v", err)
	}
}
