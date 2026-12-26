package reachability

import "net/netip"

// Verdicts for how the internet can reach this host.
const (
	VerdictDirect       = "direct"
	VerdictForwardPorts = "forward_ports"
	VerdictCarrierNAT   = "carrier_nat"
	VerdictNotListening = "not_listening"
	VerdictNotChecked   = "not_checked"
)

// cgnat is the RFC 6598 shared range carriers hand out behind their own NAT.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Verdict is the reachability answer and the single thing to do next.
type Verdict struct {
	Verdict string `json:"verdict"`
	Next    string `json:"next"`
	Ports   []int  `json:"ports,omitempty"`
}

// Judge turns port reports and the host's primary address into one verdict.
// Unreachability is only ever stated from an outside check result.
func Judge(rs []PortReport, primary string) Verdict {
	// ref: 0e1714be6e3a
	var listening, reachable, unreachable []int
	for _, r := range rs {
		if !r.Exposable() {
			continue
		}
		listening = append(listening, r.Port)
		switch r.External {
		case ExternalReachable:
			reachable = append(reachable, r.Port)
		case ExternalUnreachable:
			unreachable = append(unreachable, r.Port)
		}
	}
	addr, err := netip.ParseAddr(primary)
	addr = addr.Unmap()
	switch {
	case len(listening) == 0:
		return Verdict{Verdict: VerdictNotListening, Next: "Start the ingress so ports 80 and 443 listen on this host's network address"}
	case len(reachable) == len(listening):
		return Verdict{Verdict: VerdictDirect, Next: "Point your domain's DNS record at this server", Ports: reachable}
	case err == nil && cgnat.Contains(addr):
		return Verdict{Verdict: VerdictCarrierNAT, Next: "Use a tunnel: an address in 100.64.0.0/10 belongs to carrier NAT or an overlay network, so router port forwarding will not help", Ports: listening}
	case len(unreachable) > 0:
		return Verdict{Verdict: VerdictForwardPorts, Next: "Allow these TCP ports inbound in your router, cloud firewall or host firewall", Ports: unreachable}
	case err == nil && addr.IsPrivate():
		return Verdict{Verdict: VerdictForwardPorts, Next: "Forward these TCP ports on your router to this server, then run the outside check", Ports: listening}
	default:
		return Verdict{Verdict: VerdictNotChecked, Next: "Run the outside check to confirm these ports are reachable from the internet", Ports: listening}
	}
}
