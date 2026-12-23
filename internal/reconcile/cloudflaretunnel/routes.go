package cloudflaretunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

const (
	originErrorWindowEnv     = "APP_CLOUDFLARED_ORIGIN_ERROR_WINDOW"
	defaultOriginErrorWindow = 10 * time.Minute

	// ReasonOriginUnreachable marks a connected tunnel whose routes recently failed to reach their service.
	ReasonOriginUnreachable = "OriginUnreachable"
)

// Origin error kinds reported in Route.
const (
	OriginRefused = "refused"
	OriginTimeout = "timeout"
	OriginTLS     = "tls"
	OriginDNS     = "dns"
	OriginFailed  = "failed"
)

// Route is one public hostname rule the connector logged, with its recent origin error if any.
type Route struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
	Path     string `json:"path,omitempty"`
	Error    string `json:"error,omitempty"`
}

var (
	originServiceField = regexp.MustCompile(`originService=(\S+)`)
	dialAddressPattern = regexp.MustCompile(`dial tcp [^ ]*?:(\d{1,5})\b`)
)

// ParseRoutes reads the last route configuration in the connector log.
func ParseRoutes(logs string) []Route {
	i := strings.LastIndex(logs, configLogMarker)
	if i < 0 {
		return nil
	}
	line, _, _ := strings.Cut(logs[i:], "\n")
	_, rest, ok := strings.Cut(line, "config=")
	if !ok {
		return nil
	}
	quoted, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return nil
	}
	raw, err := strconv.Unquote(quoted)
	if err != nil {
		return nil
	}
	var cfg struct {
		Ingress []Route `json:"ingress"`
	}
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return nil
	}
	var out []Route
	for _, r := range cfg.Ingress {
		if r.Hostname != "" {
			out = append(out, Route{Hostname: r.Hostname, Service: r.Service, Path: r.Path})
		}
	}
	return out
}

func originErrorKind(line string) string {
	l := strings.ToLower(line)
	switch {
	case strings.Contains(l, "connection refused"):
		return OriginRefused
	case strings.Contains(l, "x509:") || strings.Contains(l, "tls:"):
		return OriginTLS
	case strings.Contains(l, "no such host"):
		return OriginDNS
	case strings.Contains(l, "i/o timeout") || strings.Contains(l, "no route to host"):
		return OriginTimeout
	case strings.Contains(l, "unable to reach the origin") || strings.Contains(l, "dial tcp"):
		return OriginFailed
	}
	return ""
}

// recentOriginErrors maps a failing service URL, or ":port" when the line names none, to its last error.
func recentOriginErrors(logs string, now time.Time, window time.Duration) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(logs, "\n") {
		stamp, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		at, err := time.Parse(time.RFC3339, stamp)
		if err != nil || now.Sub(at) > window || !strings.Contains(line, " ERR ") {
			continue
		}
		kind := originErrorKind(line)
		if kind == "" {
			continue
		}
		if m := originServiceField.FindStringSubmatch(line); m != nil {
			out[m[1]] = kind
		} else if m := dialAddressPattern.FindStringSubmatch(line); m != nil {
			out[":"+m[1]] = kind
		}
	}
	return out
}

func servicePort(service string) string {
	u, err := url.Parse(service)
	if err != nil {
		return ""
	}
	if p := u.Port(); p != "" {
		return p
	}
	return map[string]string{"http": "80", "https": "443"}[u.Scheme]
}

// Routes are the logged routes, each marked with its recent origin error.
func Routes(logs string, now time.Time) []Route {
	routes := ParseRoutes(logs)
	failed := recentOriginErrors(logs, now, envDuration(originErrorWindowEnv, defaultOriginErrorWindow))
	for i := range routes {
		if kind, ok := failed[routes[i].Service]; ok {
			routes[i].Error = kind
		} else if port := servicePort(routes[i].Service); port != "" {
			routes[i].Error = failed[":"+port]
		}
	}
	return routes
}

// checkOriginErrors keeps a connected tunnel from reading healthy while its origins fail.
func (c *Controller) checkOriginErrors(ctx context.Context, state *docker.ContainerState, res reconcile.Result) reconcile.Result {
	tailer, ok := c.runtime.(logTailer)
	if !ok {
		return res
	}
	logs, err := tailer.TailLogs(ctx, state.Name, envInt(logLinesEnv, defaultLogLines))
	if err != nil {
		return res
	}
	failed := recentOriginErrors(logs, c.now(), envDuration(originErrorWindowEnv, defaultOriginErrorWindow))
	for service, kind := range failed {
		return unhealthy(ReasonOriginUnreachable,
			fmt.Sprintf("connected to Cloudflare, but the connector could not reach %s recently (%s)", service, kind))
	}
	return res
}
