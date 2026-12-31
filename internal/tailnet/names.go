// Package tailnet holds the Tailscale facts Levelrail needs: names, addresses,
// keys, node status and the serve configuration. It stores nothing.
package tailnet

import (
	"net/netip"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Suffix is the parent of every MagicDNS certificate name.
const Suffix = ".ts.net"

var (
	prefixV4 = netip.MustParsePrefix("100.64.0.0/10")
	prefixV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

	keyPattern      = regexp.MustCompile(`^tskey-(auth|client)-[A-Za-z0-9-]{8,}$`)
	tagPattern      = lazyre.New(`^tag:[a-zA-Z][a-zA-Z0-9-]{0,62}$`)
	hostnamePattern = lazyre.New(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

const oauthKeyStart = "tskey-client-"

// ContainsAddr reports whether a is inside the ranges Tailscale assigns from.
func ContainsAddr(a netip.Addr) bool {
	// ref: 908db890eb25
	a = a.Unmap()
	return prefixV4.Contains(a) || prefixV6.Contains(a)
}

// IsName reports whether host is a MagicDNS name, which no public CA order here can cover.
func IsName(host string) bool {
	return strings.HasSuffix(strings.TrimSuffix(strings.ToLower(host), "."), Suffix)
}

// OnlyTailnetAddrs reports whether every resolved address is a tailnet one.
func OnlyTailnetAddrs(addrs []string) bool {
	for _, s := range addrs {
		a, err := netip.ParseAddr(s)
		if err != nil || !ContainsAddr(a) {
			return false
		}
	}
	return len(addrs) > 0
}

// ValidKey accepts an auth key or an OAuth client secret, never an API access token.
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// KeyNeedsTags reports whether key is an OAuth client secret, which Tailscale only accepts with a tag.
func KeyNeedsTags(key string) bool { return strings.HasPrefix(key, oauthKeyStart) }

// LoginKey is the value the container logs in with. OAuth secrets create
// ephemeral devices by default, which would lose the name on every restart.
func LoginKey(key string) string {
	if KeyNeedsTags(key) {
		return key + "?ephemeral=false"
	}
	return key
}

// ValidTag reports whether tag has the tag:name form.
func ValidTag(tag string) bool { return tagPattern.MatchString(tag) }

// ValidHostname reports whether name works as one DNS label.
func ValidHostname(name string) bool { return hostnamePattern.MatchString(name) }
