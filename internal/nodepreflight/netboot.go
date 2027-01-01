package nodepreflight

import (
	"net/netip"
	"slices"
	"time"
)

// Caps on self-reported interface lists. A list at its cap may be truncated.
const (
	MaxInterfaces = 32
	MaxAddresses  = 16
)

// Boot times outside these bounds are noise or hostile, so they read as unknown.
const (
	minBootUnix  = 946684800 // 2000-01-01
	maxBootAhead = 24 * time.Hour
)

// NetworkInterface is one host interface and its unicast IP addresses.
type NetworkInterface struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// NetBoot is the host's addresses and boot time. Zero values mean unknown.
type NetBoot struct {
	BootUnixSeconds int64
	Interfaces      []NetworkInterface
}

// Sanitized drops unusable values and caps sizes; nil means nothing is known.
func (n NetBoot) Sanitized(now time.Time) *NetBoot {
	// ref: 2f11a29286b6
	var out NetBoot
	if n.BootUnixSeconds >= minBootUnix && n.BootUnixSeconds <= now.Add(maxBootAhead).Unix() {
		out.BootUnixSeconds = n.BootUnixSeconds
	}
	for _, i := range n.Interfaces {
		if len(out.Interfaces) == MaxInterfaces {
			break
		}
		name := CleanOSText(i.Name)
		addrs := cleanAddresses(i.Addresses)
		if name != "" && len(addrs) > 0 {
			out.Interfaces = append(out.Interfaces, NetworkInterface{Name: name, Addresses: addrs})
		}
	}
	if out.BootUnixSeconds == 0 && len(out.Interfaces) == 0 {
		return nil
	}
	return &out
}

func cleanAddresses(raw []string) []string {
	var out []string
	for _, s := range raw {
		if len(out) == MaxAddresses {
			break
		}
		ip, err := netip.ParseAddr(s)
		if err != nil {
			continue
		}
		ip = ip.Unmap().WithZone("")
		if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
			continue
		}
		if a := ip.String(); !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}
