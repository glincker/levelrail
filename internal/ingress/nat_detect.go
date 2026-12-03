package ingress

import (
	"fmt"
	"net"
	"slices"
	"strings"
)

// NATClass says how the public address relates to this host's interfaces.
type NATClass string

// NAT classes.
const (
	NATDirect    NATClass = "direct"
	NATForwarded NATClass = "nat_forwarded"
	NATCarrier   NATClass = "cgnat"
	NATNone      NATClass = "none"
)

// InterfaceAddr is one IPv4 address on an up, non loopback interface.
type InterfaceAddr struct {
	Interface string
	IP        net.IP
	// PointToPoint marks tunnel interfaces, which say nothing about the uplink.
	PointToPoint bool
}

// virtualInterfacePrefixes are container, bridge and overlay interfaces.
var virtualInterfacePrefixes = []string{
	"docker", "br-", "veth", "cni", "flannel", "cali", "virbr", "lxc", "lxdbr", "podman", "kube",
	"tailscale", "wg", "zt", "tun", "tap", "utun", "vmnet",
}

var carrierNet = &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

const maxAutoLANAddresses = 8

func (a InterfaceAddr) uplink() bool {
	// ref: 328425b764d3
	if a.PointToPoint {
		return false
	}
	name := strings.ToLower(a.Interface)
	return !slices.ContainsFunc(virtualInterfacePrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// ClassifyNAT compares the discovered public IPv4 with the interface addresses.
// It cannot tell whether ports 80 and 443 are reachable from outside.
func ClassifyNAT(publicIP string, addrs []InterfaceAddr) NATClass {
	ip := net.ParseIP(strings.TrimSpace(publicIP)).To4()
	if ip == nil {
		return NATNone
	}
	if carrierNet.Contains(ip) {
		return NATCarrier
	}
	if !isPubliclyRoutable(ip) {
		return NATNone
	}
	var carrier, private bool
	for _, a := range addrs {
		if a.IP.Equal(ip) {
			return NATDirect
		}
		if a.uplink() {
			carrier = carrier || carrierNet.Contains(a.IP)
			private = private || a.IP.IsPrivate()
		}
	}
	if carrier && !private {
		return NATCarrier
	}
	return NATForwarded
}

// LANAddresses resolves the configured selection: "auto" (or nothing) takes the
// private IPv4 addresses of uplink interfaces, otherwise the listed ones.
func LANAddresses(selection []string, addrs []InterfaceAddr) []string {
	var out []string
	add := func(ip net.IP) {
		if v4 := ip.To4(); v4 != nil && v4.IsPrivate() && !slices.Contains(out, v4.String()) {
			out = append(out, v4.String())
		}
	}
	if len(selection) == 0 || (len(selection) == 1 && selection[0] == "auto") {
		for _, a := range addrs {
			if a.uplink() && len(out) < maxAutoLANAddresses {
				add(a.IP)
			}
		}
	} else {
		for _, s := range selection {
			add(net.ParseIP(strings.TrimSpace(s)))
		}
	}
	slices.Sort(out)
	return out
}

// HostInterfaceAddrs lists the IPv4 addresses of up, non loopback interfaces.
func HostInterfaceAddrs() ([]InterfaceAddr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("ingress: list interfaces: %w", err)
	}
	var out []InterfaceAddr
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			return nil, fmt.Errorf("ingress: addresses of %s: %w", i.Name, err)
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, InterfaceAddr{Interface: i.Name, IP: n.IP.To4(), PointToPoint: i.Flags&net.FlagPointToPoint != 0})
			}
		}
	}
	return out, nil
}
