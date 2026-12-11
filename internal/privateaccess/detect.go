// Package privateaccess finds a local Tailscale or WireGuard interface and
// works out which published ports and routes a private address could replace.
// It only reads the interface table and never handles keys or tokens.
package privateaccess

import (
	"net/netip"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/modedetect"
)

// Kind names the private network a link belongs to.
type Kind string

// Link kinds.
const (
	KindTailscale Kind = "tailscale"
	KindWireGuard Kind = "wireguard"
)

// Link is one detected private interface and its usable addresses.
type Link struct {
	Name      string   `json:"name"`
	Kind      Kind     `json:"kind"`
	Addresses []string `json:"addresses"`
}

var (
	tailnetV4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnetV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

func inTailnet(a netip.Addr) bool { return tailnetV4.Contains(a) || tailnetV6.Contains(a) }

// Detect picks the Tailscale and WireGuard links out of an interface table.
// Link-local addresses never count, they cannot carry a published port.
func Detect(ifaces []modedetect.Interface) []Link {
	// ref: 65640f550a4d
	var out []Link
	for _, i := range ifaces {
		wg := strings.HasPrefix(i.Name, "wg")
		// Only a tailscale or macOS utun interface counts: a CGNAT uplink or
		// cloud NIC can hold a 100.64.0.0/10 address too.
		tsName := strings.HasPrefix(i.Name, "tailscale") || strings.HasPrefix(i.Name, "utun")
		var addrs []netip.Addr
		for _, a := range i.Addrs {
			if !a.IsValid() || a.IsLinkLocalUnicast() || a.IsLoopback() || a.IsUnspecified() {
				continue
			}
			switch {
			case tsName && inTailnet(a):
				addrs = append(addrs, a)
			case wg && (a.IsPrivate() || inTailnet(a)):
				addrs = append(addrs, a)
			}
		}
		if len(addrs) == 0 {
			continue
		}
		link := Link{Name: i.Name, Kind: KindWireGuard}
		if tsName {
			link.Kind = KindTailscale
		}
		link.Addresses = sortedAddrs(addrs)
		out = append(out, link)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// sortedAddrs lists IPv4 first so the first entry is the one a bind uses.
func sortedAddrs(in []netip.Addr) []string {
	sort.Slice(in, func(a, b int) bool {
		if in[a].Is4() != in[b].Is4() {
			return in[a].Is4()
		}
		return in[a].Less(in[b])
	})
	out := make([]string, len(in))
	for i, a := range in {
		out[i] = a.String()
	}
	return out
}

// Pick returns the link to use: the one named pin when set, else the only
// link. Several links without a pin return false, so nothing is guessed.
func Pick(links []Link, pin string) (Link, bool) {
	if pin != "" {
		for _, l := range links {
			if l.Name == pin {
				return l, true
			}
		}
		return Link{}, false
	}
	if len(links) == 1 {
		return links[0], true
	}
	return Link{}, false
}

// Address is the address a bind should use on a link: its first IPv4, else its first address.
func (l Link) Address() string {
	if len(l.Addresses) == 0 {
		return ""
	}
	return l.Addresses[0]
}

// HasAddress reports whether addr belongs to one of the links.
func HasAddress(links []Link, addr string) bool {
	for _, l := range links {
		for _, a := range l.Addresses {
			if a == addr {
				return true
			}
		}
	}
	return false
}
