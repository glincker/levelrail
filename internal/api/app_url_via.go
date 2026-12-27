package api

import (
	"net"
	"net/netip"
	"strings"

	"github.com/glincker/levelrail/internal/ingress"
)

// How an address of GET /api/v1/apps/{name}/urls was made.
const (
	viaCustomDomain = "custom_domain"
	viaAppsDomain   = "apps_domain"
	viaAutoDNS      = "auto_dns"
	viaLANName      = "lan_name"
	viaLANDomain    = "lan_domain"
	viaTailnet      = "tailnet"
	viaIP           = "ip"
	viaLocalhost    = "localhost"
)

// The one next step offered when an app has no good address to share.
const (
	nextSetAppsDomain = "set_apps_domain"
	nextOpenOnNetwork = "open_on_network"
	nextPublishTunnel = "publish_tunnel"
	nextAddDomain     = "add_domain"
	nextStartApp      = "start_app"
	nextTurnOnNames   = "turn_on_names"
)

// tailnetRange is the CGNAT block Tailscale assigns from; net.IP.IsPrivate does not cover it.
var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

func isTailnetHost(host string) bool {
	// ref: 72d88b3f3e8d
	a, err := netip.ParseAddr(host)
	return err == nil && tailnetRange.Contains(a.Unmap())
}

// ipKindVia labels a host:port row. A private or tailnet address is never public.
func ipKindVia(host string) (kind, via string) {
	if isTailnetHost(host) {
		return accessKindLAN, viaTailnet
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return accessKindLAN, viaIP
	}
	return accessKindPublic, viaIP
}

// domainVia names how a domain row's hostname was made. base is the apps
// base domain and lanDomain the LAN domain, both possibly empty.
func domainVia(host, base, lanDomain string) string {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	switch {
	case h == ingress.LocalHost || strings.HasSuffix(h, "."+ingress.LocalHost):
		return viaLocalhost
	case strings.HasSuffix(h, ".ts.net"):
		return viaTailnet
	case base != "" && strings.HasSuffix(h, "."+strings.ToLower(base)):
		return viaAppsDomain
	case lanDomain != "" && ingress.UnderLANDomain(h, lanDomain):
		return viaLANDomain
	case strings.HasSuffix(h, ".local"):
		return viaLANName
	}
	return viaCustomDomain
}

type nextActionInput struct {
	Running      bool
	RemoteNode   bool
	PublicServer bool
	TunnelOn     bool
	HasBase      bool
	Addresses    []appAccessAddress
	// LANNameSkipped: a LAN domain exists but automatic names are off on a public host.
	LANNameSkipped bool
}

// nextAction is empty when the app already has an address worth sharing.
func nextAction(in nextActionInput) string {
	if !in.Running {
		return nextStartApp
	}
	var auto, onNetwork, closed bool
	for _, a := range in.Addresses {
		switch {
		case a.Kind == accessKindDomain && a.Via == viaAutoDNS:
			auto = true
		case a.Kind == accessKindDomain && a.Via != viaLocalhost:
			return ""
		case a.Kind == accessKindLAN && a.URL != "":
			onNetwork = true
		case a.ReachableHint == hintBoundLocalhost:
			closed = true
		}
	}
	switch {
	case in.LANNameSkipped:
		return nextTurnOnNames
	case in.RemoteNode:
		if auto {
			return ""
		}
		return nextAddDomain
	case in.PublicServer:
		if in.HasBase {
			return nextAddDomain
		}
		return nextSetAppsDomain
	case in.TunnelOn:
		return nextPublishTunnel
	case onNetwork:
		return ""
	case closed:
		return nextOpenOnNetwork
	}
	return nextAddDomain
}
