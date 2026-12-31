package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
)

const (
	tunnelProbeHeader     = "X-Tunnel-Probe"
	tunnelSetupWaitEnv    = "APP_CLOUDFLARE_TUNNEL_SETUP_WAIT" //nolint:gosec // env var name, not a credential
	tunnelSetupWait       = 30 * time.Second
	tunnelSetupRetryEvery = 3 * time.Second

	tunnelCheckOtherServer = "other_server"
	tunnelCheckNotHTTPS    = "not_https"
)

// tunnelProbeSeen counts only a probe that arrives under the host it was sent to.
type tunnelProbeSeen struct {
	host           string
	reached, https atomic.Bool
}

// tunnelProbes holds the nonces of probes in flight.
var tunnelProbes sync.Map

// probedHost is the public host the request was made to. IngressHopMiddleware has
// already dropped X-Forwarded-Host from every peer that is not trusted.
func probedHost(r *http.Request) string {
	if forwarded, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ","); strings.TrimSpace(forwarded) != "" {
		return comparableHost(forwarded)
	}
	return comparableHost(r.Host)
}

// ObserveTunnelProbe notes that our own probe arrived here and how its transport read.
// It must sit inside IngressHopMiddleware, which decides what counts as https.
func ObserveTunnelProbe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if nonce := r.Header.Get(tunnelProbeHeader); nonce != "" {
			r.Header.Del(tunnelProbeHeader)
			if v, ok := tunnelProbes.Load(nonce); ok {
				if seen, ok := v.(*tunnelProbeSeen); ok && probedHost(r) == seen.host {
					seen.https.Store(requestIsHTTPS(r))
					seen.reached.Store(true)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// startTunnelProbe registers a one-time nonce for host; stop must run once the probe is over.
func startTunnelProbe(host string) (nonce string, seen *tunnelProbeSeen, stop func()) {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	nonce = hex.EncodeToString(buf)
	seen = &tunnelProbeSeen{host: comparableHost(host)}
	tunnelProbes.Store(nonce, seen)
	return nonce, seen, func() { tunnelProbes.Delete(nonce) }
}

// dashboardProbe is one request to a public host and what this instance saw of it.
type dashboardProbe struct {
	result         string
	status         int
	reached, https bool
}

// here is true only when the request came back to this instance over https and was served.
func (p dashboardProbe) here() bool {
	return p.reached && p.https && p.status > 0 && p.status < http.StatusBadRequest
}

func probeDashboardHost(ctx context.Context, host string) dashboardProbe {
	nonce, seen, stop := startTunnelProbe(host)
	defer stop()
	result, status := probeTunnelHostname(ctx, host, nonce)
	return dashboardProbe{result: result, status: status, reached: seen.reached.Load(), https: seen.https.Load()}
}

// dashboardHostRival names what else serves host, "" when nothing does. A wildcard claim
// loses only to the primary domain, which has its own route.
func (rt *Router) dashboardHostRival(ctx context.Context, host, primary string) (string, error) {
	taken, err := rt.isStatusPageHost(ctx, host)
	if err != nil {
		return "", fmt.Errorf("check status page host: %w", err)
	}
	if taken {
		return statusPageHostLabel, nil
	}
	claims, err := rt.routeClaims(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range claims {
		if c.domain == host || (host != primary && wildcardCovers(c.domain, host)) {
			if c.app != "" && appLabelFor(ctx, c.app) == hiddenAppLabel {
				return hiddenAppLabel, nil
			}
			return c.label, nil
		}
	}
	return "", nil
}

// pointsAtDashboard reports whether this server itself routes host to the dashboard, by its
// ingress or its tunnel. A host something else holds (rival) never does, whatever it relays.
func (rt *Router) pointsAtDashboard(ctx context.Context, host string) (routed bool, rival string, err error) {
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return false, "", fmt.Errorf("read ingress settings: %w", err)
	}
	host, primary := comparableHost(host), comparableHost(settings.PrimaryDomain)
	rival, err = rt.dashboardHostRival(ctx, host, primary)
	if err != nil || rival != "" {
		return false, rival, err
	}
	if host == primary {
		return true, "", nil
	}
	service := rt.tunnelServiceURLs().Dashboard
	if service == "" || !rt.tunnelEnabled(ctx) {
		return false, "", nil
	}
	routes, err := rt.loggedTunnelRoutes(ctx)
	if errors.Is(err, cloudflaretunnel.ErrLogsUnsupported) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return tunnelServesDashboard(routes, host, service), "", nil
}

// tunnelServesDashboard follows the connector: its first matching rule wins, so a path
// rule or another service ahead of the dashboard means the whole name is not ours.
func tunnelServesDashboard(routes []cloudflaretunnel.Route, host, service string) bool {
	for _, r := range routes {
		suffix, wildcard := strings.CutPrefix(strings.ToLower(r.Hostname), "*")
		if !strings.EqualFold(r.Hostname, host) && (!wildcard || !strings.HasSuffix(strings.ToLower(host), suffix)) {
			continue
		}
		return r.Path == "" && strings.EqualFold(strings.TrimSuffix(r.Service, "/"), service)
	}
	return false
}

// verifyDashboardHost waits until host reaches this instance over https, so saving it cannot lock anyone out.
func verifyDashboardHost(ctx context.Context, host string) string {
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(tunnelSetupWaitEnv, tunnelSetupWait))
	defer cancel()
	for {
		probe := probeDashboardHost(ctx, host)
		result := probe.result
		switch {
		case result != tunnelCheckOK:
		case !probe.reached:
			result = tunnelCheckOtherServer
		case !probe.https:
			result = tunnelCheckNotHTTPS
		case !probe.here():
			result = tunnelCheckOther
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
