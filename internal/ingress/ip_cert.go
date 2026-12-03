package ingress

import (
	"net"
	"strings"
)

// IPHosting lists the IP addresses served over TLS and how each is certified.
type IPHosting struct {
	// PublicIPs order a public CA certificate when ACME is on, with the internal CA behind it.
	PublicIPs []string
	// LANIPs only ever get the internal CA, since no public CA signs a private address.
	LANIPs []string
	// Profile is the ACME certificate profile used for public IPs.
	Profile string
}

// TLSConnPolicy mirrors the one field of Caddy's TLS connection policy used here.
type TLSConnPolicy struct {
	// DefaultSNI names the certificate for a client that sends no server name,
	// as every client of an IP URL does.
	DefaultSNI string `json:"default_sni,omitempty"`
}

// routed narrows h to the addresses that have a route, or nil when none do.
func (h *IPHosting) routed(hosts []string, plainHTTP bool) *IPHosting {
	// ref: 9199df8e6209
	if h == nil || plainHTTP {
		return nil
	}
	have := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		have[host] = true
	}
	pick := func(in []string) (out []string) {
		for _, ip := range in {
			if net.ParseIP(ip) != nil && have[ip] {
				out = append(out, ip)
				delete(have, ip)
			}
		}
		return out
	}
	out := &IPHosting{PublicIPs: pick(h.PublicIPs), LANIPs: pick(h.LANIPs), Profile: strings.TrimSpace(h.Profile)}
	if len(out.PublicIPs)+len(out.LANIPs) == 0 {
		return nil
	}
	return out
}

func (h *IPHosting) without(hosts []string) []string {
	drop := make(map[string]bool, len(h.PublicIPs)+len(h.LANIPs))
	for _, ip := range append(append([]string{}, h.PublicIPs...), h.LANIPs...) {
		drop[ip] = true
	}
	var out []string
	for _, host := range hosts {
		if !drop[host] {
			out = append(out, host)
		}
	}
	return out
}

// apply puts the IP policies first (Caddy takes the first match) and sets the
// default server name. DNS-01 is never used: it cannot validate an address.
func (h *IPHosting) apply(server *Server, app *TLSApp, opts RoutesOptions) {
	if h == nil || app == nil || app.Automation == nil {
		return
	}
	var policies []AutomationPolicy
	if len(h.PublicIPs) > 0 {
		issuers := []any{NewInternalIssuer()}
		if opts.ACMEEnabled {
			acme := NewACMEIssuer(opts.ACMEEmail, opts.ACMEDirectoryURL, opts.HTTPPort)
			acme.Profile = h.Profile
			issuers = withInternalFallback(acme, opts.FallbackCertLifetime)
		}
		policies = append(policies, AutomationPolicy{Subjects: h.PublicIPs, Issuers: issuers})
	}
	if len(h.LANIPs) > 0 {
		policies = append(policies, AutomationPolicy{Subjects: h.LANIPs, Issuers: []any{NewInternalIssuer()}})
	}
	app.Automation.Policies = append(policies, app.Automation.Policies...)
	// Behind 1:1 NAT the local address is private, so the public IP is the useful default.
	sni := append(append([]string{}, h.PublicIPs...), h.LANIPs...)[0]
	server.TLSConnPolicies = []TLSConnPolicy{{DefaultSNI: sni}}
}
