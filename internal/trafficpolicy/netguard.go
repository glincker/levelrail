package trafficpolicy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// Environment switches that let forwarders reach non-public addresses.
const (
	EnvForwardAllowPrivate  = "APP_FORWARDER_ALLOW_PRIVATE_NETWORKS"
	EnvForwardAllowLoopback = "APP_FORWARDER_ALLOW_LOOPBACK"
)

// ErrBlockedTarget is returned when a forwarder URL resolves to an address
// the egress guard refuses.
var ErrBlockedTarget = errors.New("trafficpolicy: forward target address is not allowed")

// BlockedTargetMessage is what a caller is told about ErrBlockedTarget. The
// resolved address stays in the server log.
const BlockedTargetMessage = "resolves to an address that is not allowed"

// EgressGuard decides which addresses an external forwarder may reach.
// Metadata and link-local ranges are refused even when private is allowed,
// mirroring platformimport.NetworkPolicy.
type EgressGuard struct {
	AllowPrivate  bool
	AllowLoopback bool
	// Own lists this server's addresses, refused like loopback.
	Own []netip.Addr
}

// EgressGuardFromEnv reads the two switches above. ownHosts are the configured
// addresses of this server, for a control plane that cannot see them on an interface.
func EgressGuardFromEnv(getenv func(string) string, ownHosts ...string) EgressGuard {
	if getenv == nil {
		getenv = os.Getenv
	}
	p, _ := strconv.ParseBool(getenv(EnvForwardAllowPrivate))
	lo, _ := strconv.ParseBool(getenv(EnvForwardAllowLoopback))
	return EgressGuard{AllowPrivate: p, AllowLoopback: lo, Own: ownAddrs(ownHosts)}
}

// ownAddrs joins the interface addresses with what every host is or resolves to.
func ownAddrs(hosts []string) []netip.Addr {
	var out []netip.Addr
	ifaces, _ := net.InterfaceAddrs()
	for _, a := range ifaces {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr().Unmap())
		}
	}
	var names []string
	for _, h := range hosts {
		if ip, err := netip.ParseAddr(h); err == nil {
			out = append(out, ip.Unmap())
		} else if h != "" {
			names = append(names, h)
		}
	}
	return append(out, ownNames.addrs(names, time.Now())...)
}

var (
	metadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fd00:ec2::/32"),
		netip.MustParsePrefix("100.100.100.200/32"),
	}
	internalPrefixes = []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("fec0::/10"),
		netip.MustParsePrefix("0.0.0.0/8"),
	}
	// Transition ranges whose IPv4 destination cannot be read from the address.
	opaquePrefixes = []netip.Prefix{
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("2001::/32"),
	}
	nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour   = netip.MustParsePrefix("2002::/16")
)

// embeddedIPv4 is the IPv4 destination a NAT64 or 6to4 address stands for.
func embeddedIPv4(addr netip.Addr) (netip.Addr, bool) {
	b := addr.As16()
	switch {
	case nat64Prefix.Contains(addr):
		return netip.AddrFrom4([4]byte(b[12:16])), true
	case sixToFour.Contains(addr):
		return netip.AddrFrom4([4]byte(b[2:6])), true
	}
	return netip.Addr{}, false
}

// Check reports whether addr may be dialed.
func (g EgressGuard) Check(addr netip.Addr) error {
	// Zoned addresses are not comparable with the ranges below.
	if addr.Zone() != "" {
		return fmt.Errorf("%w: %s has an IPv6 zone", ErrBlockedTarget, addr)
	}
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() {
		return fmt.Errorf("%w: %s", ErrBlockedTarget, addr)
	}
	for _, pre := range metadataPrefixes {
		if pre.Contains(addr) {
			return fmt.Errorf("%w: %s is a metadata or link-local address", ErrBlockedTarget, addr)
		}
	}
	for _, pre := range opaquePrefixes {
		if pre.Contains(addr) {
			return fmt.Errorf("%w: %s is an IPv6 transition address", ErrBlockedTarget, addr)
		}
	}
	// The shared list adds metadata addresses that sit inside private ranges.
	if netguard.NeverAllowed(addr) {
		return fmt.Errorf("%w: %s is a metadata or link-local address", ErrBlockedTarget, addr)
	}
	if addr.IsLoopback() {
		if g.AllowLoopback {
			return nil
		}
		return fmt.Errorf("%w: %s is loopback (set %s=true to permit)", ErrBlockedTarget, addr, EnvForwardAllowLoopback)
	}
	if !g.AllowLoopback && slices.Contains(g.Own, addr) {
		return fmt.Errorf("%w: %s is this server (set %s=true to permit)", ErrBlockedTarget, addr, EnvForwardAllowLoopback)
	}
	if v4, ok := embeddedIPv4(addr); ok {
		return g.Check(v4)
	}
	internal := addr.IsPrivate()
	for _, pre := range internalPrefixes {
		if pre.Contains(addr) {
			internal = true
		}
	}
	if internal && !g.AllowPrivate {
		return fmt.Errorf("%w: %s is a private address (set %s=true to permit)", ErrBlockedTarget, addr, EnvForwardAllowPrivate)
	}
	return nil
}

// Resolver is the DNS surface CheckTarget needs; *net.Resolver satisfies it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// ResolvedTarget is an external forwarder URL pinned to one checked address.
type ResolvedTarget struct {
	Scheme     string
	Host       string
	Port       string
	Addr       netip.Addr
	BasePath   string
	ServerName string
}

// Dial is the ip:port Caddy should connect to.
func (t ResolvedTarget) Dial() string {
	return net.JoinHostPort(t.Addr.String(), t.Port)
}

// TargetPort is the port a forwarder URL connects to.
func TargetPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

// CheckTarget resolves rawURL and checks every address it resolves to, so a
// name with one public and one private record is refused as a whole.
func (g EgressGuard) CheckTarget(ctx context.Context, r Resolver, rawURL string) (ResolvedTarget, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return ResolvedTarget{}, fmt.Errorf("trafficpolicy: parse forward url: invalid url")
	}
	t := ResolvedTarget{Scheme: u.Scheme, Host: u.Hostname(), Port: TargetPort(u), BasePath: u.EscapedPath()}
	if u.Scheme == "https" {
		t.ServerName = u.Hostname()
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		if err := g.Check(ip); err != nil {
			return ResolvedTarget{}, err
		}
		t.Addr = ip.Unmap()
		return t, nil
	}
	addrs, err := r.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return ResolvedTarget{}, fmt.Errorf("trafficpolicy: resolve %s: %w", u.Hostname(), err)
	}
	if len(addrs) == 0 {
		return ResolvedTarget{}, fmt.Errorf("trafficpolicy: resolve %s: no addresses", u.Hostname())
	}
	for _, a := range addrs {
		if err := g.Check(a); err != nil {
			return ResolvedTarget{}, err
		}
	}
	t.Addr = addrs[0].Unmap()
	return t, nil
}
