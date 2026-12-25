// Package domainreach decides how visitors reach a domain: directly, through a
// tunnel, over a tailnet, or with a DNS-01 certificate. It reads no network or store.
package domainreach

import (
	"cmp"
	"strings"
)

// Mode is how a domain is reached, which decides its certificate path.
type Mode string

// Modes a domain can be in. Undetermined and NotApplicable cannot be chosen.
const (
	Auto          Mode = "auto"
	Direct        Mode = "direct"
	Tunnel        Mode = "tunnel"
	DNS01         Mode = "dns01"
	Tailnet       Mode = "tailnet"
	Undetermined  Mode = "undetermined"
	NotApplicable Mode = "not_applicable"
)

// Sources of a result.
const (
	SourceDetected = "detected"
	SourceOverride = "override"
)

// Reasons behind a result.
const (
	ReasonOverride            = "override"
	ReasonCustomCert          = "custom_certificate"
	ReasonUpstreamTLS         = "upstream_proxy"
	ReasonConnectorRoute      = "connector_route"
	ReasonExistingCertificate = "existing_certificate"
	ReasonNoEvidence          = "no_evidence"
	ReasonTailnetAddress      = "tailnet_address"
	// The server is behind NAT, or the CA could not connect, and the DNS provider manages the zone.
	ReasonBehindNAT        = "behind_nat_dns_provider"
	ReasonPortsUnreachable = "ports_unreachable_dns_provider"
	// ReasonDNS01Failed remembers that a detected DNS-01 could not issue, so it is not picked again.
	ReasonDNS01Failed = "dns01_failed"
)

// Zone says whether a DNS provider manages a host's zone.
type Zone int

// Zone states. Unknown is a failed lookup and never counts as an answer.
const (
	ZoneUnknown Zone = iota
	ZoneNotManaged
	// ZoneInactive means the provider holds the zone but does not serve it yet.
	ZoneInactive
	ZoneManaged
)

// Facts is everything Detect decides from.
type Facts struct {
	Override Mode
	// Previous is the last stored detection; a detected tunnel stays until an operator leaves it.
	Previous Mode
	// PreviousReason is why Previous was stored.
	PreviousReason  string
	Blocked         string
	ConnectorRouted bool
	// TailnetAddress means the name only leads to a private tailnet address.
	TailnetAddress bool
	// PublicCert means a public CA certificate is already stored for the host.
	PublicCert bool
	// BehindNAT, PortsUnreachable and ZoneManaged are false when unknown.
	BehindNAT        bool
	PortsUnreachable bool
	// ZoneManaged means the DNS-01 provider in use manages and serves the domain's zone.
	ZoneManaged bool
	// DNS01Failed means an order failed after DNS-01 was detected.
	DNS01Failed bool
}

// Result is the effective mode and why.
type Result struct {
	Mode       Mode
	Source     string
	Reason     string
	Suggestion Mode
}

// Settable reports whether an operator may choose m.
func Settable(m Mode) bool { return m == Direct || m == Tunnel || m == DNS01 || m == Tailnet }

// Private reports whether m must never place an order with a public certificate authority.
func Private(m Mode) bool { return m == Tunnel || m == Tailnet }

// Detect returns the effective mode; the first matching rule wins.
func Detect(f Facts) Result {
	// ref: 127e570abfe1
	switch {
	case f.Blocked != "":
		return Result{Mode: NotApplicable, Source: SourceDetected, Reason: f.Blocked}
	case Settable(f.Override):
		return Result{Mode: f.Override, Source: SourceOverride, Reason: ReasonOverride}
	case f.TailnetAddress:
		return Result{Mode: Tailnet, Source: SourceDetected, Reason: ReasonTailnetAddress}
	case f.Previous == Tunnel:
		return Result{Mode: Tunnel, Source: SourceDetected, Reason: ReasonConnectorRoute}
	case f.ConnectorRouted && !f.PublicCert:
		return Result{Mode: Tunnel, Source: SourceDetected, Reason: ReasonConnectorRoute}
	case f.Previous == DNS01 && f.DNS01Failed && !f.PublicCert:
		return Result{Mode: Direct, Source: SourceDetected, Reason: ReasonDNS01Failed}
	case f.Previous == DNS01:
		// Sticky: after issuance a return to HTTP-01 would break renewal behind NAT.
		return Result{Mode: DNS01, Source: SourceDetected, Reason: cmp.Or(f.PreviousReason, ReasonBehindNAT)}
	case f.ConnectorRouted:
		// A working public certificate is never replaced without a click.
		return Result{Mode: Direct, Source: SourceDetected, Reason: ReasonExistingCertificate, Suggestion: Tunnel}
	case f.PublicCert:
		return Result{Mode: Direct, Source: SourceDetected, Reason: ReasonExistingCertificate}
	case f.Previous == Direct && f.PreviousReason == ReasonDNS01Failed:
		return Result{Mode: Direct, Source: SourceDetected, Reason: ReasonDNS01Failed}
	case f.ZoneManaged && f.PortsUnreachable:
		return Result{Mode: DNS01, Source: SourceDetected, Reason: ReasonPortsUnreachable}
	case f.ZoneManaged && f.BehindNAT:
		return Result{Mode: DNS01, Source: SourceDetected, Reason: ReasonBehindNAT}
	}
	return Result{Mode: Undetermined, Source: SourceDetected, Reason: ReasonNoEvidence}
}

// Covers reports whether a routed hostname, possibly a one-label wildcard, covers host.
func Covers(routes []string, host string) bool {
	host = strings.ToLower(host)
	_, parent, _ := strings.Cut(host, ".")
	for _, r := range routes {
		r = strings.ToLower(r)
		if r == host || (parent != "" && r == "*."+parent) {
			return true
		}
	}
	return false
}
