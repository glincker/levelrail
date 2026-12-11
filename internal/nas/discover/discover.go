// Package discover finds NAS and Docker hosts on the private networks the
// server is directly attached to, by mDNS browse and TCP port probe.
package discover

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// maxSubnets bounds how many attached networks one scan covers.
const maxSubnets = 8

// scanPrefix is the widest network probed around each of the server's addresses.
const scanPrefix = 24

// DialFunc matches net.Dialer.DialContext.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// ListenFunc opens the socket one mDNS query is sent from.
type ListenFunc func(ctx context.Context, local net.IP) (net.PacketConn, error)

// Options configures one scan. Zero limits take the package defaults.
type Options struct {
	// Interfaces are the server's own addresses with their masks. Non private IPv4 entries are ignored.
	Interfaces []*net.IPNet
	// Dial probes one port, nil means a plain TCP dialer.
	Dial DialFunc
	// Listen opens the mDNS socket, nil means a UDP socket on the interface address.
	Listen ListenFunc

	Timeout     time.Duration
	DialTimeout time.Duration
	MDNSWindow  time.Duration
	Workers     int
	MaxHosts    int
}

// Host is one machine that answered.
type Host struct {
	IP       string
	Name     string
	Vendor   string
	Services []string
}

// Result is what one scan covered and found.
type Result struct {
	Subnets []string
	Hosts   []Host
	// Truncated means the address cap left part of a subnet unprobed.
	Truncated bool
	// Incomplete means the time limit ended the scan early.
	Incomplete bool
}

type target struct {
	local  netip.Addr
	prefix netip.Prefix
}

func targets(ifaces []*net.IPNet) []target {
	// ref: ca299caf5ff1
	var out []target
	for _, ipn := range ifaces {
		addr, ok := netip.AddrFromSlice(ipn.IP.To4())
		ones, bits := ipn.Mask.Size()
		if !ok || bits != 32 || !addr.IsPrivate() {
			continue
		}
		prefix := netip.PrefixFrom(addr, max(ones, scanPrefix)).Masked()
		if len(out) < maxSubnets && !slices.ContainsFunc(out, func(t target) bool { return t.prefix == prefix }) {
			out = append(out, target{local: addr, prefix: prefix})
		}
	}
	slices.SortFunc(out, func(a, b target) int { return a.prefix.Addr().Compare(b.prefix.Addr()) })
	return out
}

// Subnets lists the networks a scan of ifaces would cover.
func Subnets(ifaces []*net.IPNet) []string {
	out := []string{}
	for _, t := range targets(ifaces) {
		out = append(out, t.prefix.String())
	}
	return out
}

func (o *Options) defaults() {
	if o.Dial == nil {
		o.Dial = (&net.Dialer{}).DialContext
	}
	if o.Listen == nil {
		o.Listen = listenUDP
	}
	o.Timeout = positive(o.Timeout, 30*time.Second)
	o.DialTimeout = positive(o.DialTimeout, 400*time.Millisecond)
	o.MDNSWindow = positive(o.MDNSWindow, 2*time.Second)
	o.Workers = positive(o.Workers, 64)
	o.MaxHosts = positive(o.MaxHosts, 512)
}

func positive[T int | time.Duration](v, fallback T) T {
	if v > 0 {
		return v
	}
	return fallback
}

// found accumulates evidence from both methods, keyed by address.
type found struct {
	mu    sync.Mutex
	hosts map[netip.Addr]*evidence
}

type evidence struct {
	name, vendor string
	services     map[string]bool
}

func (f *found) add(ip netip.Addr, name, vendor, serviceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.hosts[ip]
	if e == nil {
		e = &evidence{services: map[string]bool{}}
		f.hosts[ip] = e
	}
	if e.name == "" {
		e.name = name
	}
	if e.vendor == "" {
		e.vendor = vendor
	}
	if serviceID != "" {
		e.services[serviceID] = true
	}
}

// list drops addresses with no service (printers and phones answer device-info) and the server's own.
func (f *found) list(own map[netip.Addr]bool) []Host {
	f.mu.Lock()
	defer f.mu.Unlock()
	ips := make([]netip.Addr, 0, len(f.hosts))
	for ip, e := range f.hosts {
		if !own[ip] && len(e.services) > 0 {
			ips = append(ips, ip)
		}
	}
	slices.SortFunc(ips, netip.Addr.Compare)
	out := make([]Host, 0, len(ips))
	for _, ip := range ips {
		e := f.hosts[ip]
		h := Host{IP: ip.String(), Name: e.name, Vendor: e.vendor}
		for _, s := range services {
			if e.services[s.id] {
				h.Services = append(h.Services, s.id)
			}
		}
		out = append(out, h)
	}
	return out
}

// Scan probes the private networks of o.Interfaces and returns the hosts offering a known service.
func Scan(ctx context.Context, o Options) Result {
	o.defaults()
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()

	nets := targets(o.Interfaces)
	res := Result{Subnets: Subnets(o.Interfaces)}
	own := map[netip.Addr]bool{}
	for _, ipn := range o.Interfaces {
		if a, ok := netip.AddrFromSlice(ipn.IP.To4()); ok {
			own[a] = true
		}
	}
	f := &found{hosts: map[netip.Addr]*evidence{}}

	var wg sync.WaitGroup
	for _, t := range nets {
		wg.Go(func() { browse(ctx, o, t, f) })
	}
	res.Truncated = probe(ctx, o, nets, own, f)
	wg.Wait()

	res.Hosts = f.list(own)
	res.Incomplete = ctx.Err() != nil
	return res
}
