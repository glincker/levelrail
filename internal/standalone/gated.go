package standalone

import (
	"net"
	"net/netip"
	"slices"

	"github.com/glincker/levelrail/internal/docker"
)

// Backends is every way to dial a set of containers without their domain.
type Backends struct {
	ports map[int]bool
	ips   map[netip.Addr]bool
	own   map[netip.Addr]bool
}

// NewBackends starts an empty set; own adds addresses of this server beyond its interfaces.
func NewBackends(own []string) *Backends {
	// ref: 0033faf451bf
	b := &Backends{ports: map[int]bool{}, ips: map[netip.Addr]bool{}, own: map[netip.Addr]bool{}}
	for _, a := range interfaceAddrs() { // loopback is refused even without this list
		b.own[a] = true
	}
	for _, s := range own {
		b.addOwn(s)
	}
	return b
}

// interfaceAddrs is a variable so tests can give this server a LAN address.
var interfaceAddrs = func() []netip.Addr {
	addrs, _ := net.InterfaceAddrs()
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr().Unmap())
		}
	}
	return out
}

// onThisServer reports whether a is loopback, an interface of this server or one of own.
func onThisServer(a netip.Addr, own []string) bool {
	a = a.Unmap().WithZone("")
	if a.IsLoopback() || slices.Contains(interfaceAddrs(), a) {
		return true
	}
	return slices.ContainsFunc(own, func(s string) bool {
		o, err := netip.ParseAddr(s)
		return err == nil && o.Unmap() == a
	})
}

func (b *Backends) addOwn(s string) {
	if a, err := netip.ParseAddr(s); err == nil {
		b.own[a.Unmap()] = true
	}
}

// Add records a running container's published ports and network addresses.
func (b *Backends) Add(c docker.ContainerState) {
	if !c.Running {
		return
	}
	for _, p := range c.Ports {
		if p.HostPort > 0 {
			b.ports[p.HostPort] = true
			b.addOwn(p.HostIP)
		}
	}
	for _, n := range c.Networks {
		if a, err := netip.ParseAddr(n.IPAddress); err == nil {
			b.ips[a.Unmap()] = true
		}
	}
}

// AddHostPort records a port a host network container listens on.
func (b *Backends) AddHostPort(port int) {
	if port > 0 {
		b.ports[port] = true
	}
}

// Reaches reports whether dialing ip:port lands on one of the containers.
func (b *Backends) Reaches(dial string) bool {
	ap, err := netip.ParseAddrPort(dial)
	if err != nil {
		return false
	}
	a := ap.Addr().Unmap()
	if b.ips[a] {
		return true
	}
	return b.ports[int(ap.Port())] && (a.IsLoopback() || a.IsUnspecified() || b.own[a])
}
