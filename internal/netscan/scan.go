// Package netscan finds hosts with open web ports on the private networks this server is attached to.
package netscan

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// widestPrefix bounds one scan to 1024 addresses; autoPrefix is what an unnamed scan covers.
const (
	widestPrefix = 22
	autoPrefix   = 24
)

// ErrRange means a range is not a private network this server is on, or is too large.
var ErrRange = errors.New("netscan: only private ranges of this server's own networks, /22 or smaller, can be scanned")

// Dialer opens one probe connection.
type Dialer func(ctx context.Context, network, address string) (net.Conn, error)

// Options bound one scan.
type Options struct {
	Ports   []int
	Workers int
	Timeout time.Duration
	Dial    Dialer
}

// Host is one address that answered on at least one port.
type Host struct {
	Address string `json:"address"`
	Ports   []int  `json:"ports"`
}

// LocalNetwork is one interface address on a private IPv4 network.
type LocalNetwork struct {
	Interface string
	Address   netip.Prefix
}

// container and VM bridges only hold this server's own workloads.
var skippedInterfaces = []string{"docker", "br-", "veth", "cni", "flannel", "podman", "virbr"}

// LocalNetworks lists the private IPv4 networks of the up, non loopback interfaces.
func LocalNetworks() ([]LocalNetwork, error) {
	// ref: 329601ca8bcd
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("netscan: list interfaces: %w", err)
	}
	var out []LocalNetwork
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 ||
			slices.ContainsFunc(skippedInterfaces, func(p string) bool { return strings.HasPrefix(i.Name, p) }) {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
				out = append(out, LocalNetwork{Interface: i.Name, Address: p})
			}
		}
	}
	return out, nil
}

// Ranges resolves what to scan: the requested CIDR when it lies inside a local network,
// otherwise the /24 around each of this server's private addresses.
func Ranges(local []LocalNetwork, requested string) ([]netip.Prefix, error) {
	if requested == "" {
		var out []netip.Prefix
		for _, n := range local {
			p := netip.PrefixFrom(n.Address.Addr(), max(n.Address.Bits(), autoPrefix)).Masked()
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
		if len(out) == 0 {
			return nil, ErrRange
		}
		return out, nil
	}
	p, err := netip.ParsePrefix(requested)
	if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() < widestPrefix {
		return nil, ErrRange
	}
	p = p.Masked()
	for _, n := range local {
		if n.Address.Masked().Contains(p.Addr()) && p.Bits() >= n.Address.Bits() {
			return []netip.Prefix{p}, nil
		}
	}
	return nil, ErrRange
}

// Scan probes every host address in ranges except skip. It returns what it found when ctx ends.
func Scan(ctx context.Context, ranges []netip.Prefix, skip []netip.Addr, o Options) []Host {
	if o.Dial == nil {
		o.Dial = (&net.Dialer{}).DialContext
	}
	type probe struct {
		addr netip.Addr
		port int
	}
	jobs := make(chan probe)
	var mu sync.Mutex
	found := map[netip.Addr][]int{}
	var wg sync.WaitGroup
	for range max(o.Workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				dctx, cancel := context.WithTimeout(ctx, o.Timeout)
				conn, err := o.Dial(dctx, "tcp", net.JoinHostPort(j.addr.String(), strconv.Itoa(j.port)))
				cancel()
				if err != nil {
					continue
				}
				_ = conn.Close()
				mu.Lock()
				found[j.addr] = append(found[j.addr], j.port)
				mu.Unlock()
			}
		}()
	}
feed:
	for _, r := range ranges {
		for a := r.Addr(); a.IsValid() && r.Contains(a); a = a.Next() {
			// The first and last address of a range are the network and broadcast addresses.
			if r.Bits() < 31 && (a == r.Addr() || !r.Contains(a.Next())) || slices.Contains(skip, a) {
				continue
			}
			for _, port := range o.Ports {
				select {
				case jobs <- probe{a, port}:
				case <-ctx.Done():
					break feed
				}
			}
		}
	}
	close(jobs)
	wg.Wait()
	addrs := make([]netip.Addr, 0, len(found))
	for a := range found {
		addrs = append(addrs, a)
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	out := make([]Host, 0, len(addrs))
	for _, a := range addrs {
		slices.Sort(found[a])
		out = append(out, Host{Address: a.String(), Ports: found[a]})
	}
	return out
}
