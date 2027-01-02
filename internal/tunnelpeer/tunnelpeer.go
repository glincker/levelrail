// Package tunnelpeer identifies requests that arrive from the platform's own
// tunnel connector, the only source whose CF-Connecting-IP is believed.
package tunnelpeer

import (
	"context"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/envnum"
)

// Header carries the visitor address Cloudflare saw.
const Header = "Cf-Connecting-Ip"

const (
	envMaxAge          = "APP_CLOUDFLARED_TRUST_MAX_AGE"
	envLookupTimeout   = "APP_CLOUDFLARED_CHECK_TIMEOUT"
	defaultMaxAge      = 2 * time.Second
	maxMaxAge          = 5 * time.Second // a freed address can be reused, so the setting is capped
	defaultLookupLimit = 5 * time.Second
)

// Lookup returns the running connector's current addresses, none when the
// tunnel is off or the connector cannot be told apart from other processes.
type Lookup func(ctx context.Context) ([]netip.Addr, error)

// Source describes the connector as the reconciler last saw it.
type Source struct {
	Lookup Lookup
	// Subnet is the connector's own network; peers outside it are never looked up.
	Subnet netip.Prefix
	// Fingerprint changes when the connector does, which drops the cached answer.
	Fingerprint string
}

type flight struct {
	done chan struct{}
	gen  uint64
}

var state struct {
	mu       sync.Mutex
	src      Source
	addrs    []netip.Addr
	checked  time.Time
	gen      uint64
	inflight *flight
	onToggle func()
}

// SetOnToggle registers what to run when the tunnel is switched on or off.
func SetOnToggle(fn func()) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.onToggle = fn
}

// Enable records how to find the connector.
func Enable(s Source) {
	// ref: 9914ba137441
	set(s)
}

// Disable stops trusting any source.
func Disable() { set(Source{}) }

func set(s Source) {
	state.mu.Lock()
	toggled := (state.src.Lookup == nil) != (s.Lookup == nil)
	if toggled || s.Subnet != state.src.Subnet || s.Fingerprint != state.src.Fingerprint {
		dropLocked()
	}
	state.src = s
	notify := state.onToggle
	state.mu.Unlock()
	if toggled && notify != nil {
		notify()
	}
}

// Invalidate forgets the cached address, including one still being looked up.
func Invalidate() {
	state.mu.Lock()
	defer state.mu.Unlock()
	dropLocked()
}

func dropLocked() {
	state.addrs, state.checked, state.inflight = nil, time.Time{}, nil
	state.gen++
}

// Enabled reports whether the tunnel is on, even if no address is trusted.
func Enabled() bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.src.Lookup != nil
}

// fromConnector answers from an address no older than the max age. Past half
// that age one background lookup refreshes it, so traffic rarely waits.
func fromConnector(ctx context.Context, peer netip.Addr) bool {
	maxAge := min(envDuration(envMaxAge, defaultMaxAge), maxMaxAge)
	state.mu.Lock()
	if state.src.Lookup == nil || !state.src.Subnet.Contains(peer) {
		state.mu.Unlock()
		return false
	}
	age := time.Since(state.checked)
	fresh := !state.checked.IsZero() && age < maxAge
	var f *flight
	if !fresh || age >= maxAge/2 {
		f = refreshLocked(ctx)
	}
	if fresh {
		defer state.mu.Unlock()
		return slices.Contains(state.addrs, peer)
	}
	state.mu.Unlock()
	select {
	case <-f.done:
	case <-ctx.Done():
		return false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return f.gen == state.gen && slices.Contains(state.addrs, peer)
}

// refreshLocked joins the lookup in flight or starts one outside the lock.
func refreshLocked(ctx context.Context) *flight {
	if state.inflight != nil {
		return state.inflight
	}
	f := &flight{done: make(chan struct{}), gen: state.gen}
	state.inflight = f
	lookup := state.src.Lookup
	// A client that hangs up must not leave an empty answer cached for others.
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), envDuration(envLookupTimeout, defaultLookupLimit))
	go func() {
		defer close(f.done)
		defer cancel()
		started := time.Now()
		addrs, err := lookup(lctx)
		if err != nil {
			addrs = nil
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		if f.gen == state.gen {
			state.addrs, state.checked, state.inflight = addrs, started, nil
		}
	}()
	return f
}

// Visitor returns the visitor address when remoteAddr is the connector and
// headerValues holds exactly one usable address.
func Visitor(ctx context.Context, remoteAddr string, headerValues []string) (netip.Addr, bool) {
	if len(headerValues) != 1 {
		return netip.Addr{}, false
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	v, err := netip.ParseAddr(strings.TrimSpace(headerValues[0]))
	if err != nil || v.Zone() != "" {
		return netip.Addr{}, false
	}
	v = v.Unmap()
	// A loopback visitor would inherit the trust given to local callers.
	if v.IsLoopback() || v.IsUnspecified() || v.IsMulticast() || !fromConnector(ctx, peer.Unmap()) {
		return netip.Addr{}, false
	}
	return v, true
}

func envDuration(name string, fallback time.Duration) time.Duration {
	return envnum.DurationNonNeg(strings.TrimSpace(os.Getenv(name)), fallback)
}
