package egressproxy

import (
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

// Default limits.
const (
	defaultConnect     = 10 * time.Second
	defaultIdle        = 60 * time.Second
	defaultMaxTunnels  = 16
	defaultBytesPerMin = int64(256 << 20)
)

// Config holds the proxy limits. Zero values mean "use the default".
type Config struct {
	ConnectTimeout time.Duration
	IdleTimeout    time.Duration
	// MaxTunnels caps simultaneous connections per plugin.
	MaxTunnels int
	// BytesPerMinute caps traffic per plugin in both directions combined.
	BytesPerMinute int64
	// AllowPrivate lets targets that resolve to internal addresses through,
	// except link-local and cloud metadata addresses.
	// The caller decides it, usually from egress.EnvAllowPrivate.
	AllowPrivate bool
}

// ConfigFromEnv builds a Config from APP_PLUGIN_EGRESS_* variables.
// Unparseable values are ignored so a typo keeps the safe default.
func ConfigFromEnv(lookup func(string) (string, bool)) Config {
	get := func(k string) string {
		v, _ := lookup(k)
		return strings.TrimSpace(v)
	}
	var c Config
	if d, err := time.ParseDuration(get(egress.EnvConnectTimeout)); err == nil && d > 0 {
		c.ConnectTimeout = d
	}
	if d, err := time.ParseDuration(get(egress.EnvIdleTimeout)); err == nil && d > 0 {
		c.IdleTimeout = d
	}
	if n, err := strconv.Atoi(get(egress.EnvMaxTunnels)); err == nil && n > 0 {
		c.MaxTunnels = n
	}
	if n, err := strconv.ParseInt(get(egress.EnvBytesPerMinute), 10, 64); err == nil && n > 0 {
		c.BytesPerMinute = n
	}
	if b, err := strconv.ParseBool(get(egress.EnvAllowPrivate)); err == nil {
		c.AllowPrivate = b
	}
	return c
}

func (c Config) withDefaults() Config {
	if c.ConnectTimeout <= 0 {
		c.ConnectTimeout = defaultConnect
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = defaultIdle
	}
	if c.MaxTunnels <= 0 {
		c.MaxTunnels = defaultMaxTunnels
	}
	if c.BytesPerMinute <= 0 {
		c.BytesPerMinute = defaultBytesPerMin
	}
	return c
}

// StaticAllowlist is a simple Allowlist. Entries are "host" (port 443 only)
// or "host:port" (that port only); hosts match exactly, ignoring case.
type StaticAllowlist map[string][]string

// Allowed implements Allowlist.
func (s StaticAllowlist) Allowed(plugin, host string, port int) bool {
	host = strings.ToLower(host)
	for _, e := range s[plugin] {
		e = strings.ToLower(strings.TrimSpace(e))
		eh, ep := e, 443
		if i := strings.LastIndexByte(e, ':'); i > 0 {
			n, err := strconv.Atoi(e[i+1:])
			if err != nil {
				continue
			}
			eh, ep = e[:i], n
		}
		if eh == host && ep == port {
			return true
		}
	}
	return false
}
