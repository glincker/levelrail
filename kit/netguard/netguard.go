// Package netguard builds HTTP clients and validates URLs for user-configured
// outbound requests such as webhooks, refusing loopback, private, link-local,
// and other internal addresses to prevent server-side request forgery. The
// check runs at dial time, so redirects and DNS rebinding are covered.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// AllowPrivateEnv names the env var that, when true, lets outbound
// notification requests reach internal addresses (for example a
// self-hosted chat server on a private IP).
const AllowPrivateEnv = "APP_NOTIFY_ALLOW_PRIVATE_NETWORKS"

// ErrBlockedAddress is returned when a dial targets an internal address
// while AllowPrivateEnv is not enabled.
var ErrBlockedAddress = errors.New("netguard: destination address is internal and not allowed")

var extraBlocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("fec0::/10"),
}

var nat64Prefixes = []netip.Prefix{
	netip.MustParsePrefix("64:ff9b::/96"),
}

// localNAT64 is the operator-chosen NAT64 range: the embedded IPv4 can sit at several offsets
// (RFC 6052), so no address in it can be judged and all are refused.
var localNAT64 = netip.MustParsePrefix("64:ff9b:1::/48")

var sixToFour = netip.MustParsePrefix("2002::/16")

// AllowPrivate reports whether AllowPrivateEnv is set to a true value.
func AllowPrivate() bool { return Allowed(AllowPrivateEnv) }

var allowSource atomic.Pointer[func(name string) (allowed, known bool)]

// SetAllowSource lets a live setting answer for an opt-in name before its env var is read.
// known false falls through to the env var; nil removes the source.
func SetAllowSource(fn func(name string) (allowed, known bool)) {
	if fn == nil {
		allowSource.Store(nil)
		return
	}
	allowSource.Store(&fn)
}

// Allowed reports whether the opt-in called name is on, from the live source or its env var.
func Allowed(name string) bool {
	if fn := allowSource.Load(); fn != nil {
		if allowed, known := (*fn)(name); known {
			return allowed
		}
	}
	v, err := strconv.ParseBool(os.Getenv(name))
	return err == nil && v
}

// IsBlocked reports whether addr is an address an outbound notification
// must not reach unless AllowPrivateEnv is enabled.
func IsBlocked(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsPrivate() || localNAT64.Contains(addr.WithZone("")) {
		return true
	}
	for _, p := range extraBlocked {
		if p.Contains(addr) {
			return true
		}
	}
	if embedded, ok := embeddedIPv4(addr); ok {
		return IsBlocked(embedded)
	}
	return false
}

// NeverAllowed reports whether addr is a link-local, local NAT64 or cloud metadata address, which
// no opt-in unlocks, also when it is tunneled in a NAT64 or 6to4 address.
func NeverAllowed(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || localNAT64.Contains(addr) || slices.Contains(metadataAddrs, addr) {
		return true
	}
	embedded, ok := embeddedIPv4(addr)
	return ok && NeverAllowed(embedded)
}

// Refused reports whether addr must not be reached, given whether private networks are allowed.
func Refused(addr netip.Addr, allowPrivate bool) bool {
	return NeverAllowed(addr) || (!allowPrivate && IsBlocked(addr))
}

// embeddedIPv4 extracts the IPv4 address a NAT64 or 6to4 address
// tunnels to, since those reach the embedded address, not a public one.
func embeddedIPv4(addr netip.Addr) (netip.Addr, bool) {
	if !addr.Is6() {
		return netip.Addr{}, false
	}
	b := addr.As16()
	for _, p := range nat64Prefixes {
		if p.Contains(addr) {
			return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
		}
	}
	if sixToFour.Contains(addr) {
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// control runs after DNS resolution, on the exact IP about to be dialed,
// so a hostname that re-resolves to an internal address is still caught.
func control(_, address string, _ syscall.RawConn) error {
	return controlAllowing(AllowPrivateEnv)(address)
}

// controlAllowing is control with a caller-chosen set of opt-in env vars:
// any one of them being true lets the dial through, except to a NeverAllowed address.
func controlAllowing(allowEnvs ...string) func(address string) error {
	return func(address string) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return fmt.Errorf("netguard: parse dial address %q: %w", address, err)
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return fmt.Errorf("netguard: parse dial address %q: %w", address, err)
		}
		if NeverAllowed(ip) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
		}
		if slices.ContainsFunc(allowEnvs, Allowed) {
			return nil
		}
		if OwnAddressRefused(address) {
			return fmt.Errorf("%w: %s is this server (set %s=true to allow)", ErrBlockedAddress, ip, AllowServerAddressEnv)
		}
		if IsBlocked(ip) {
			if len(allowEnvs) == 0 {
				return fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
			}
			return fmt.Errorf("%w: %s (set %s=true to allow)", ErrBlockedAddress, ip, allowEnvs[0])
		}
		return nil
	}
}

// LiveDial is d.DialContext for a Control that follows a live setting. A connection to an
// internal address asks Control again before each write, so a pooled one, HTTP/2 included,
// cannot outlive the opt-in that allowed it. Control must not use its RawConn.
func LiveDial(d *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := d.DialContext(ctx, network, addr)
		if err != nil || d.Control == nil {
			return conn, err
		}
		remote := conn.RemoteAddr().String()
		if ap, perr := netip.ParseAddrPort(remote); perr == nil && !IsBlocked(ap.Addr()) && !serverAddress(ap.Addr()) {
			return conn, nil
		}
		return &liveConn{Conn: conn, check: func() error { return d.Control(network, remote, nil) }}, nil
	}
}

type liveConn struct {
	net.Conn
	check   func() error
	refused atomic.Pointer[error]
}

func (c *liveConn) Write(b []byte) (int, error) {
	if err := c.check(); err != nil {
		c.refused.Store(&err)
		_ = c.Close()
		return 0, err
	}
	return c.Conn.Write(b)
}

// Read reports the refusal rather than the close it caused, which HTTP/2 would show the caller.
func (c *liveConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err != nil {
		if r := c.refused.Load(); r != nil {
			return n, *r
		}
	}
	return n, err
}

// NewClient returns an HTTP client whose every connection, including
// redirects, is refused when it targets an internal address. It ignores
// HTTP(S)_PROXY, since a proxy would dial the destination on our behalf
// and bypass the check.
func NewClient() *http.Client {
	return NewClientAllowing(AllowPrivateEnv)
}

// NewClientAllowing is NewClient with its own opt-in env vars, so one
// feature can allow private addresses without relaxing the others. The
// first name is the one shown in the refusal message. Turning an
// opt-in off also ends the connections it let through, see LiveDial.
func NewClientAllowing(allowEnvs ...string) *http.Client {
	check := controlAllowing(allowEnvs...)
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   func(_, address string, _ syscall.RawConn) error { return check(address) },
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           LiveDial(dialer),
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          20,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
}

// ErrInvalidURL is returned by ValidateURL for a URL that is not an
// absolute http(s) URL with a host.
var ErrInvalidURL = errors.New("netguard: not an absolute http or https URL")

// ValidateURL rejects, at configuration time, a URL every later send would
// refuse: a non-http(s) URL, a loopback or private IP literal, localhost, or
// a hostname whose every resolved address is internal. A hostname that does
// not resolve here is accepted, since resolution can differ at send time.
func ValidateURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ErrInvalidURL
	}
	host := strings.ToLower(u.Hostname())
	if ip, perr := netip.ParseAddr(host); perr == nil && NeverAllowed(ip) {
		return fmt.Errorf("%w: %s", ErrBlockedAddress, host)
	}
	if AllowPrivate() {
		return nil
	}
	blocked := fmt.Errorf("%w: %s (set %s=true on the control plane to allow internal destinations)", ErrBlockedAddress, host, AllowPrivateEnv)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return blocked
	}
	if ip, perr := netip.ParseAddr(host); perr == nil {
		if IsBlocked(ip) {
			return blocked
		}
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, lerr := net.DefaultResolver.LookupNetIP(lookupCtx, "ip", host)
	if lerr != nil || len(addrs) == 0 {
		return nil
	}
	for _, a := range addrs {
		if !IsBlocked(a) {
			return nil
		}
	}
	return blocked
}
