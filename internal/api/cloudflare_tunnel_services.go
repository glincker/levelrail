package api

import (
	"net"
	"strconv"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

const (
	tunnelHostGateway      = "host.docker.internal"
	tunnelDefaultHTTPSPort = "443"
	dsmFirewallNotice      = "connected to Cloudflare, but the host firewall blocks the connector network: allow these ports in DSM under Control Panel > Security > Firewall"
)

// tunnelServices are the service URLs to paste into a public hostname, from the real listeners.
type tunnelServices struct {
	// Dashboard is empty when the dashboard listens on loopback only, which the connector cannot reach.
	Dashboard string `json:"dashboard,omitempty"`
	Apps      string `json:"apps"`
}

// WithIngressListenAddr records where the ingress listens for HTTPS, for the tunnel service URLs.
func WithIngressListenAddr(https string) Option {
	return func(rt *Router) { rt.ingressHTTPSListenAddr = https }
}

// concreteListenHost is the one address a listener is bound to, empty when it listens everywhere.
func concreteListenHost(addr string) (host string, loopback bool) {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return "", false
	}
	ip := net.ParseIP(h)
	switch {
	case ip == nil:
		return "", h == "localhost"
	case ip.IsLoopback():
		return "", true
	case ip.IsUnspecified():
		return "", false
	}
	return ip.String(), false
}

func (rt *Router) tunnelServiceURLs() tunnelServices {
	var out tunnelServices
	if _, loopback := concreteListenHost(rt.dashboardListenAddr); !loopback {
		out.Dashboard = rt.protectOrigin(cloudflarehub.ProtectTargetDashboard)
	}
	port := tunnelDefaultHTTPSPort
	if _, p, err := net.SplitHostPort(rt.ingressHTTPSListenAddr); err == nil && p != "" && p != "0" {
		port = p
	}
	if rt.ingressBoundPorts != nil {
		if _, https := rt.ingressBoundPorts(); https > 0 {
			port = strconv.Itoa(https)
		}
	}
	host, _ := concreteListenHost(rt.ingressHTTPSListenAddr)
	if host == "" {
		host = tunnelHostGateway
	}
	out.Apps = "https://" + net.JoinHostPort(host, port)
	return out
}

// hostIsSynology says whether firewall rules belong in DSM instead of a shell command.
func hostIsSynology() bool {
	return nodepreflight.DetectHostPlatform(installKindReadFile, "").Kind == nodepreflight.PlatformSynology
}
