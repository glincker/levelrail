package agentaddr

import "net/netip"

// Dial is what the TLS session of a connected agent shows about the address it used.
type Dial struct {
	// ServerName is the name the agent asked for. Go sends none for an IP address.
	ServerName string
	// LocalIP is the address of this end of the connection.
	LocalIP string
}

// Dial results.
const (
	// UsesKnown means Address is one of the known addresses.
	UsesKnown = "known"
	// UsesOther means Address is a name this control plane does not remember.
	UsesOther = "other"
	// UsesUnknownIP means the agent dials an IP address and nothing proves which one.
	UsesUnknownIP = "unknown_ip"
)

// Usage is the answer of Classify.
type Usage struct {
	Kind    string
	Address string
}

// Classify says which address an agent dialed. It never guesses: an unclear IP is reported as such.
func Classify(d Dial, known []string) Usage {
	// ref: b6cb8b5e43a6
	if d.ServerName != "" {
		name, ok := Canonical(d.ServerName)
		if !ok {
			return Usage{Kind: UsesOther}
		}
		for _, k := range known {
			if Same(k, name) {
				return Usage{Kind: UsesKnown, Address: k}
			}
		}
		return Usage{Kind: UsesOther, Address: name}
	}
	local, err := netip.ParseAddr(d.LocalIP)
	if err != nil {
		return Usage{Kind: UsesUnknownIP}
	}
	local = local.Unmap()
	match, otherPublic := "", false
	for _, k := range known {
		ip, err := netip.ParseAddr(k)
		if err != nil {
			continue
		}
		switch ip = ip.Unmap(); {
		case ip == local:
			match = k
		case public(ip):
			otherPublic = true
		}
	}
	// Behind address translation a dial to a public address arrives on a private one.
	if match == "" || (!public(local) && otherPublic) {
		return Usage{Kind: UsesUnknownIP}
	}
	return Usage{Kind: UsesKnown, Address: match}
}

var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

func public(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedRange.Contains(ip)
}
