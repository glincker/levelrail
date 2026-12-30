// Package vmranges finds Mac routes that overlap the address ranges the VM uses. Read only.
package vmranges

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

// Route is one IPv4 entry of the Mac's routing table.
type Route struct {
	Prefix    netip.Prefix
	Interface string
}

// Clash is a route that covers part of a range the VM uses.
type Clash struct {
	Range string `json:"range"` // "container" or "gateway"
	Uses  string `json:"uses"`
	Route string `json:"route"`
	Via   string `json:"interface"`
}

// Message names the clash in one sentence.
func (c Clash) Message() string {
	// ref: 631b9bdb1cc9
	return fmt.Sprintf("the Mac route %s on %s overlaps the VM's %s range %s; traffic to it may fail inside the VM",
		c.Route, c.Via, c.Range, c.Uses)
}

// ParseRoutes reads `netstat -rn -f inet`. Default, loopback and unreadable rows are skipped.
func ParseRoutes(out string) []Route {
	var routes []Route
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || strings.HasPrefix(f[3], "lo") {
			continue
		}
		if p, ok := parseDestination(f[0]); ok {
			routes = append(routes, Route{Prefix: p, Interface: f[3]})
		}
	}
	return routes
}

// parseDestination expands netstat's short forms such as 10/8 and 192.168.1.
func parseDestination(s string) (netip.Prefix, bool) {
	addr, mask, hasMask := strings.Cut(s, "/")
	octets := strings.Split(addr, ".")
	if len(octets) > 4 {
		return netip.Prefix{}, false
	}
	bits := 8 * len(octets)
	if hasMask {
		n, err := strconv.Atoi(mask)
		if err != nil || n <= 0 || n > 32 {
			return netip.Prefix{}, false
		}
		bits = n
	}
	for len(octets) < 4 {
		octets = append(octets, "0")
	}
	a, err := netip.ParseAddr(strings.Join(octets, "."))
	if err != nil || !a.Is4() {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(a, bits).Masked(), true
}

// Check compares routes with the ranges in o.
func Check(routes []Route, o guest.Options) []Clash {
	var out []Clash
	pool, perr := netip.ParsePrefix(o.DockerPool)
	gateway, gerr := netip.ParseAddr(o.HostGateway)
	for _, r := range routes {
		if perr == nil && r.Prefix.Overlaps(pool) {
			out = append(out, Clash{Range: "container", Uses: o.DockerPool, Route: r.Prefix.String(), Via: r.Interface})
		}
		if gerr == nil && r.Prefix.Contains(gateway) {
			out = append(out, Clash{Range: "gateway", Uses: o.HostGateway, Route: r.Prefix.String(), Via: r.Interface})
		}
	}
	return out
}
