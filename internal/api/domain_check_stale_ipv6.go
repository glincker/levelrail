package api

import (
	"context"
	"net/netip"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/tailnet"
)

// staleIPv6Addresses returns AAAA answers that send IPv6 visitors elsewhere while IPv4 is right.
// The same /64 counts as this server: the probed source address can be a temporary one.
func staleIPv6Addresses(resolved, expected []string) []string {
	// ref: d8e505f37be3
	var mine []netip.Prefix
	tailnetMode, tailnetV6 := false, false
	for _, e := range expected {
		a, err := netip.ParseAddr(e)
		if err != nil {
			continue
		}
		inTailnet := tailnet.ContainsAddr(a)
		tailnetMode = tailnetMode || inTailnet
		if !a.Is6() || a.Is4In6() {
			continue
		}
		bits := 64
		if inTailnet {
			// Every device of a tailnet shares the /64, so only the exact address is this server.
			bits, tailnetV6 = a.BitLen(), true
		}
		p, _ := a.Prefix(bits)
		mine = append(mine, p)
	}
	var stale []string
	for _, r := range resolved {
		a, err := netip.ParseAddr(r)
		if err != nil || !a.Is6() || a.Is4In6() {
			continue
		}
		if slices.ContainsFunc(mine, func(p netip.Prefix) bool { return p.Contains(a) }) {
			return nil
		}
		// Without this server's own tailnet IPv6 address nothing can be said about this one.
		if tailnetMode && !tailnetV6 && tailnet.ContainsAddr(a) {
			continue
		}
		stale = append(stale, r)
	}
	return stale
}

// flagStaleIPv6 stops a domain with a leftover AAAA record from reading as connected.
func (rt *Router) flagStaleIPv6(ctx context.Context, resp *domainCheckResponse, expected []string) {
	if resp.Status != domainCheckStatusConnected && resp.Status != domainCheckStatusPropagating {
		return
	}
	// Without a detected public address we cannot know this server has no such IPv6.
	if len(rt.detectedPublicIPs(ctx)) == 0 {
		return
	}
	resolved := resp.ResolvedHosts
	var authoritative []string
	for _, s := range resp.Authoritative {
		authoritative = append(authoritative, s.Addresses...)
	}
	// The zone's own answer wins over this host's cache, which may still hold a deleted record.
	if len(authoritative) > 0 {
		slices.Sort(authoritative)
		resolved = slices.Compact(authoritative)
	}
	if stale := staleIPv6Addresses(resolved, expected); len(stale) > 0 {
		resp.StaleIPv6 = stale
		resp.Status = domainCheckStatusResolvesElsewhere
		// The hint carries the fix to the CLI and other clients that only print hints.
		if !slices.ContainsFunc(resp.Hints, func(h domaindoctor.DNSHint) bool { return h.Code == domaindoctor.HintAAAAElsewhere }) {
			resp.Hints = append(resp.Hints, domaindoctor.DNSHint{Code: domaindoctor.HintAAAAElsewhere,
				Message: "Delete the AAAA record pointing IPv6 visitors at " + strings.Join(stale, ", ") + ", or point it at this server."})
		}
	}
}
