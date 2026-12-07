package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// shedLimits are the live caps for expensive read routes.
type shedLimits struct {
	maxInflight int
	queue       int
	wait        time.Duration
}

// loadShedder bounds how many expensive reads run at once; the rest wait in
// a short FIFO queue and are then turned away so Docker and the telemetry
// database are not hit by an unbounded pile of fan-out requests.
type loadShedder struct {
	mu       sync.Mutex
	inflight int
	waiters  []chan struct{}
}

func (s *loadShedder) acquire(ctx context.Context, l shedLimits) bool {
	// ref: 93545ba8c333
	s.mu.Lock()
	if s.inflight < l.maxInflight {
		s.inflight++
		s.mu.Unlock()
		return true
	}
	if len(s.waiters) >= l.queue {
		s.mu.Unlock()
		return false
	}
	ch := make(chan struct{})
	s.waiters = append(s.waiters, ch)
	s.mu.Unlock()

	timer := time.NewTimer(l.wait)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, w := range s.waiters {
		if w == ch {
			s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
			return false
		}
	}
	// A release already handed this waiter the slot.
	return true
}

func (s *loadShedder) release(l shedLimits) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.waiters) > 0 && s.inflight <= l.maxInflight {
		close(s.waiters[0])
		s.waiters = s.waiters[1:]
		return
	}
	s.inflight--
}

// expensiveReadPaths are the summary and list reads that fan out to Docker or
// the telemetry database; writes, auth, health and streams are never listed.
var expensiveReadPaths = map[string]bool{
	"/api/v1/apps":                      true,
	"/api/v1/apps-summary":              true,
	"/api/v1/apps-metrics":              true,
	"/api/v1/system/status":             true,
	"/api/v1/logs/access":               true,
	"/api/v1/deployments/summary":       true,
	"/api/v1/pipelines/summary":         true,
	"/api/v1/usage/summary":             true,
	"/api/v1/cloud/summary":             true,
	"/api/v1/security/summary":          true,
	"/api/v1/backups/summary":           true,
	"/api/v1/slo/summary":               true,
	"/api/v1/traffic/summary":           true,
	"/api/v1/databases/upgrade-summary": true,
}

func isExpensiveRead(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	p := r.URL.Path
	if expensiveReadPaths[p] {
		return true
	}
	// /api/v1/apps/{name}/metrics
	rest, ok := strings.CutPrefix(p, "/api/v1/apps/")
	return ok && strings.HasSuffix(rest, "/metrics") && strings.Count(rest, "/") == 1
}

func (rt *Router) shedLimitsNow(ctx context.Context) shedLimits {
	set := rt.changesSettings()
	return shedLimits{
		maxInflight: set.Limit(ctx, runtimesettings.KeyExpensiveMaxInflight),
		queue:       set.Limit(ctx, runtimesettings.KeyExpensiveQueue),
		wait:        time.Duration(set.Limit(ctx, runtimesettings.KeyExpensiveWaitMS)) * time.Millisecond,
	}
}

// requestAuthenticated reports whether r carries a live credential, so
// anonymous floods are rejected by auth without ever holding a slot.
func (rt *Router) requestAuthenticated(r *http.Request) bool {
	if pinned, found, usable := rt.pinnedSessionFor(r); found {
		return usable && pinned.userID != ""
	}
	if _, ok := rt.currentSessionUserID(r); ok {
		return true
	}
	token, ok := bearerToken(r)
	if !ok {
		return false
	}
	rec, err := rt.lookupBearerRecord(r.Context(), token)
	if err != nil || rec == nil || rec.RevokedAt != nil {
		return false
	}
	return rec.ExpiresAt == nil || time.Now().Before(*rec.ExpiresAt)
}

func loadShedMiddleware(s *loadShedder, limits func(context.Context) shedLimits, authed func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isExpensiveRead(r) || !authed(r) {
				next.ServeHTTP(w, r)
				return
			}
			l := limits(r.Context())
			if !s.acquire(r.Context(), l) {
				writeOverloaded(w, l.wait)
				return
			}
			defer s.release(l)
			next.ServeHTTP(w, r)
		})
	}
}

func writeOverloaded(w http.ResponseWriter, wait time.Duration) {
	secs := max(int((wait+time.Second-1)/time.Second), 1)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	msg := "the server is busy with other requests"
	writeJSON(w, http.StatusTooManyRequests, typedError{
		Error: msg, Code: errCodeOverloaded, Message: msg,
		Fix: fixForCode(errCodeOverloaded), RequestID: w.Header().Get(requestIDHeader),
	})
}
