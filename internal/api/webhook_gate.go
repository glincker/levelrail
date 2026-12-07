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

// webhookGate bounds inbound webhook handlers in flight. Per sender limits do not stop a storm from many
// addresses, and each handler buffers up to the full payload, so the global count bounds memory.
type webhookGate struct {
	mu       sync.Mutex
	inflight int
	perIP    map[string]int
	wake     chan struct{}
}

// acquire takes a slot under limit and under perIP for ip, waiting up to wait; the limits are passed per
// call so a saved change applies at once. The per address cap keeps one slow sender from holding every slot.
func (g *webhookGate) acquire(ctx context.Context, ip string, limit, perIP int, wait time.Duration) bool {
	// ref: 0fb249daa8e5
	var timer *time.Timer
	for {
		g.mu.Lock()
		if g.inflight < limit && g.perIP[ip] < perIP {
			g.inflight++
			if g.perIP == nil {
				g.perIP = map[string]int{}
			}
			g.perIP[ip]++
			g.mu.Unlock()
			if timer != nil {
				timer.Stop()
			}
			return true
		}
		if g.wake == nil {
			g.wake = make(chan struct{})
		}
		ch := g.wake
		g.mu.Unlock()
		if wait <= 0 {
			return false
		}
		if timer == nil {
			timer = time.NewTimer(wait)
		}
		select {
		case <-ch:
		case <-timer.C:
			return false
		case <-ctx.Done():
			timer.Stop()
			return false
		}
	}
}

func (g *webhookGate) release(ip string) {
	g.mu.Lock()
	g.inflight--
	if g.perIP[ip] <= 1 {
		delete(g.perIP, ip)
	} else {
		g.perIP[ip]--
	}
	if g.wake != nil {
		close(g.wake)
		g.wake = nil
	}
	g.mu.Unlock()
}

// isInboundWebhook matches the unauthenticated delivery routes that read a sender's payload.
func isInboundWebhook(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/v1/webhooks/") || strings.HasPrefix(p, "/api/v1/hooks/") || p == "/api/v1/github-app/webhook"
}

func (rt *Router) webhookGateMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isInboundWebhook(r) {
			next.ServeHTTP(w, r)
			return
		}
		ctx := r.Context()
		limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAPIWebhookMaxConcurrent)
		perIP := webhookPerIPLimit(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAPIWebhookMaxPerIP), limit)
		wait := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAPIWebhookQueueWaitMS)) * time.Millisecond
		ip := clientIP(r)
		if !rt.webhookGate.acquire(ctx, ip, limit, perIP, wait) {
			w.Header().Set("Retry-After", strconv.Itoa(webhookRetryAfterSeconds(wait)))
			writeError(w, http.StatusTooManyRequests, "too many webhook deliveries in flight, retry shortly")
			return
		}
		defer rt.webhookGate.release(ip)
		// A sender that trickles its body would otherwise hold the slot until the server's general timeout.
		if d := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAPIWebhookReadTimeoutMS)) * time.Millisecond; d > 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
		}
		next.ServeHTTP(w, r)
	})
}

// webhookPerIPLimit is the per address share: the saved value, or a quarter of the global limit when 0.
func webhookPerIPLimit(saved, limit int) int {
	if saved > 0 {
		return min(saved, limit)
	}
	return max(1, limit/4)
}

// webhookRetryAfterSeconds tells a refused sender to come back after about one queue wait.
func webhookRetryAfterSeconds(wait time.Duration) int {
	return max(1, int((wait+time.Second-1)/time.Second))
}
