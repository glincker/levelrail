package cloudflaretunnel

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

const (
	hostnamesTTLEnv     = "APP_CLOUDFLARED_HOSTNAMES_TTL"
	defaultHostnamesTTL = 30 * time.Second
)

// RouteReader caches the connector's routed hostnames so callers do not tail its log every time.
type RouteReader struct {
	mu    sync.Mutex
	at    time.Time
	hosts []string
}

// Hostnames returns the routed hostnames, nil when the tunnel is off or the connector cannot be read.
func (r *RouteReader) Hostnames(ctx context.Context, st Store, runtime docker.Runtime, prefix string) []string {
	settings, err := st.GetCloudflareTunnelSettings(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil || !settings.Enabled || runtime == nil {
		r.at, r.hosts = time.Time{}, nil
		return nil
	}
	if !r.at.IsZero() && time.Since(r.at) < envDuration(hostnamesTTLEnv, defaultHostnamesTTL) {
		return slices.Clone(r.hosts)
	}
	logs, found, err := Logs(ctx, runtime, prefix, math.MaxInt)
	switch {
	case err != nil:
		return nil
	case !found:
		r.hosts = nil
	// The route line is printed only on change, so keep the last one once the tail rolls past it.
	case strings.Contains(logs, configLogMarker):
		r.hosts = RoutedHostnames(logs)
	}
	r.at = time.Now()
	return slices.Clone(r.hosts)
}

// RoutedHostnames lists the public hostnames the connector log routes to this host, from its last published configuration.
func RoutedHostnames(logs string) []string {
	// ref: b75ab915d52c
	i := strings.LastIndex(logs, configLogMarker)
	if i < 0 {
		return nil
	}
	line, _, _ := strings.Cut(logs[i:], "\n")
	line = strings.ReplaceAll(line, `\"`, `"`)
	var out []string
	for _, rule := range strings.Split(line, `"hostname":"`)[1:] {
		host, rest, found := strings.Cut(rule, `"`)
		host = strings.ToLower(strings.TrimSpace(host))
		if !found || host == "" || !strings.Contains(rest, "//"+originHost) || slices.Contains(out, host) {
			continue
		}
		out = append(out, host)
	}
	slices.Sort(out)
	return out
}
