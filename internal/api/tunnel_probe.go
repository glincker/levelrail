package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const (
	tunnelProbeHeader     = "X-Tunnel-Probe"
	tunnelSetupWaitEnv    = "APP_CLOUDFLARE_TUNNEL_SETUP_WAIT" //nolint:gosec // env var name, not a credential
	tunnelSetupWait       = 30 * time.Second
	tunnelSetupRetryEvery = 3 * time.Second

	tunnelCheckOtherServer = "other_server"
	tunnelCheckNotHTTPS    = "not_https"
)

type tunnelProbeSeen struct{ reached, https atomic.Bool }

// tunnelProbes holds the nonces of probes in flight.
var tunnelProbes sync.Map

// ObserveTunnelProbe notes that our own probe arrived here and how its transport read.
// It must sit inside IngressHopMiddleware, which decides what counts as https.
func ObserveTunnelProbe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if nonce := r.Header.Get(tunnelProbeHeader); nonce != "" {
			r.Header.Del(tunnelProbeHeader)
			if v, ok := tunnelProbes.Load(nonce); ok {
				if seen, ok := v.(*tunnelProbeSeen); ok {
					seen.https.Store(requestIsHTTPS(r))
					seen.reached.Store(true)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// verifyDashboardHost waits until host reaches this instance over https, so saving it cannot lock anyone out.
func verifyDashboardHost(ctx context.Context, host string) string {
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(tunnelSetupWaitEnv, tunnelSetupWait))
	defer cancel()
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	nonce := hex.EncodeToString(buf)
	seen := &tunnelProbeSeen{}
	tunnelProbes.Store(nonce, seen)
	defer tunnelProbes.Delete(nonce)
	for {
		result, _ := probeTunnelHostname(ctx, host, nonce)
		switch {
		case result != tunnelCheckOK:
		case !seen.reached.Load():
			result = tunnelCheckOtherServer
		case !seen.https.Load():
			result = tunnelCheckNotHTTPS
		}
		if result == tunnelCheckOK {
			return result
		}
		select {
		case <-ctx.Done():
			return result
		case <-time.After(tunnelSetupRetryEvery):
		}
	}
}

// waitForHostname waits until host answers through Cloudflare, returning the last result otherwise.
func waitForHostname(ctx context.Context, host string) string {
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(tunnelSetupWaitEnv, tunnelSetupWait))
	defer cancel()
	for {
		result, _ := probeTunnelHostname(ctx, host, "")
		if result == tunnelCheckOK {
			return result
		}
		select {
		case <-ctx.Done():
			return result
		case <-time.After(tunnelSetupRetryEvery):
		}
	}
}
