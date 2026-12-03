package ingress

import (
	"context"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"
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
	// DefaultRoute marks the interface the default route leaves through.
	DefaultRoute bool
	// InContainer marks addresses of a container's network namespace.
	InContainer bool
}

// virtualInterfacePrefixes are container, bridge and overlay interfaces.
var virtualInterfacePrefixes = []string{
	"docker", "br-", "veth", "cni", "flannel", "cali", "virbr", "lxc", "lxdbr", "podman", "kube",
	"tailscale", "wg", "zt", "tun", "tap", "utun", "vmnet",
	"bridge", "vboxnet", "incusbr", "cilium", "nerdctl", "weave", "vxlan",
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
// private IPv4 addresses of uplink interfaces, the default route's first, and
// nothing inside a container. Otherwise the listed ones, in the listed order.
func LANAddresses(selection []string, addrs []InterfaceAddr) []string {
	var out []string
	add := func(ip net.IP) {
		if v4 := ip.To4(); v4 != nil && v4.IsPrivate() && !slices.Contains(out, v4.String()) {
			out = append(out, v4.String())
		}
	}
	if len(selection) == 0 || (len(selection) == 1 && selection[0] == "auto") {
		for _, preferred := range []bool{true, false} {
			for _, a := range addrs {
				if a.DefaultRoute == preferred && !a.InContainer && a.uplink() && len(out) < maxAutoLANAddresses {
					add(a.IP)
				}
			}
		}
	} else {
		for _, s := range selection {
			add(net.ParseIP(strings.TrimSpace(s)))
		}
	}
	return out
}

// HostInterfaceAddrs lists the IPv4 addresses of up, non loopback interfaces.
func HostInterfaceAddrs() ([]InterfaceAddr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("ingress: list interfaces: %w", err)
	}
	var out []InterfaceAddr
	contained, source := runningInContainer(), defaultRouteSource()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			return nil, fmt.Errorf("ingress: addresses of %s: %w", i.Name, err)
		}
		onRoute := slices.ContainsFunc(addrs, func(a net.Addr) bool {
			n, ok := a.(*net.IPNet)
			return ok && source != nil && n.IP.Equal(source)
		})
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, InterfaceAddr{
					Interface: i.Name, IP: n.IP.To4(), PointToPoint: i.Flags&net.FlagPointToPoint != 0,
					DefaultRoute: onRoute, InContainer: contained,
				})
			}
		}
	}
	return out, nil
}

// defaultRouteSource is the address the kernel would send from by default.
// Connecting a UDP socket only consults the routing table; nothing is sent.
func defaultRouteSource() net.IP {
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "udp4", "192.0.2.1:9")
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()
	if a, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return a.IP
	}
	return nil
}

func runningInContainer() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return os.Getenv("container") != "" || os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}
