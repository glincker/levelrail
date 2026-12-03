package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/desktopmode"
	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/store"
)

// lanOpenRestrictionOwner marks the DOCKER-USER restrictions this feature owns, followed by the bound address.
const lanOpenRestrictionOwner = "lan-open/"

const lanOpenResolveTimeout = 3 * time.Second

// hostInterfaceNets lists up interfaces with their subnets; replaced in tests.
var hostInterfaceNets = func() map[string][]*net.IPNet {
	out := map[string][]*net.IPNet{}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, aerr := ifc.Addrs()
		if aerr != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				out[ifc.Name] = append(out[ifc.Name], ipn)
			}
		}
	}
	return out
}

// hostDefaultRouteIface names the lowest-metric IPv4 default route interface, "" when unknown; replaced in tests.
var hostDefaultRouteIface = func() string {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	best, metric := "", -1
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		if m, err := strconv.Atoi(f[6]); err == nil && (metric < 0 || m < metric) {
			best, metric = f[0], m
		}
	}
	return best
}

// lanOpenResolve resolves a configured public hostname; replaced in tests.
var lanOpenResolve = func(ctx context.Context, host string) ([]net.IP, error) {
	ctx, cancel := context.WithTimeout(ctx, lanOpenResolveTimeout)
	defer cancel()
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

func lanSkipInterface(name string) bool {
	// ref: 357d5b2418de
	if skipInterface(name) {
		return true
	}
	for _, p := range []string{"wg", "tun", "utun", "tap", "tailscale", "zt", "cni", "lxdbr", "lxcbr", "virbr", "incusbr", "podman", "flannel", "cali", "vmnet"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// privateSubnet returns the subnet of ipn when both of its ends are private and it can hold other hosts.
func privateSubnet(ipn *net.IPNet) (ip, subnet string, ok bool) {
	v4 := ipn.IP.To4()
	ones, bits := ipn.Mask.Size()
	if v4 == nil || bits != 32 || ones < 8 || ones > 30 || !v4.IsPrivate() {
		return "", "", false
	}
	first := v4.Mask(ipn.Mask)
	last := slices.Clone(first)
	for i := range last {
		last[i] |= ^ipn.Mask[i]
	}
	if !first.IsPrivate() || !last.IsPrivate() {
		return "", "", false
	}
	return v4.String(), (&net.IPNet{IP: first, Mask: ipn.Mask}).String(), true
}

// privateLANNetwork picks the private IPv4 and subnet to open, preferring the default route interface.
func privateLANNetwork() (ip, subnet string) {
	byIface := hostInterfaceNets()
	names := make([]string, 0, len(byIface))
	for n := range byIface {
		if !lanSkipInterface(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if def := hostDefaultRouteIface(); slices.Contains(names, def) {
		names = []string{def}
	}
	for _, n := range names {
		for _, ipn := range byIface[n] {
			if a, s, ok := privateSubnet(ipn); ok {
				return a, s
			}
		}
	}
	return "", ""
}

// lanOpenBehindNAT explains why the public address points at a NAT in front of this server, or ""; it only warns.
func (rt *Router) lanOpenBehindNAT(ctx context.Context) string {
	if rt.publicHost == "" {
		return ""
	}
	ips := []net.IP{net.ParseIP(strings.Trim(rt.publicHost, "[]"))}
	if ips[0] == nil {
		var err error
		if ips, err = lanOpenResolve(ctx, rt.publicHost); err != nil || len(ips) == 0 {
			return "the public address " + rt.publicHost + " could not be resolved, so NAT from the internet cannot be ruled out"
		}
	}
	own := map[string]bool{}
	for _, list := range hostInterfaceNets() {
		for _, ipn := range list {
			own[ipn.IP.String()] = true
		}
	}
	for _, ip := range ips {
		if !ip.IsLoopback() && !ip.IsPrivate() && !own[ip.String()] {
			return "the public address " + ip.String() + " is not on this server, so it sits behind NAT (as cloud VMs do) and a private address here may be reachable from the internet"
		}
	}
	return ""
}

const (
	envLANOpenProbeTTL     = "APP_LAN_OPEN_PROBE_CACHE_TTL"
	lanOpenProbeTTLDefault = 10 * time.Second
)

type lanProbeResult struct {
	why string
	at  time.Time
}

type lanProbeCache struct {
	mu   sync.Mutex
	seen map[string]lanProbeResult
}

// lanProbe runs a DNS or firewall probe, reusing a recent answer when cached is set.
func (rt *Router) lanProbe(ctx context.Context, cached bool, key string, run func() string) string {
	ttl := lanOpenProbeTTLDefault
	if v, err := time.ParseDuration(os.Getenv(envLANOpenProbeTTL)); err == nil && v >= 0 {
		ttl = v
	}
	c := &rt.lanProbes
	if cached {
		c.mu.Lock()
		r, ok := c.seen[key]
		c.mu.Unlock()
		if ok && time.Since(r.at) < ttl {
			return r.why
		}
	}
	why := run()
	// A cancelled request says nothing about the host.
	if ctx.Err() == nil {
		c.mu.Lock()
		if c.seen == nil {
			c.seen = map[string]lanProbeResult{}
		}
		c.seen[key] = lanProbeResult{why, time.Now()}
		c.mu.Unlock()
	}
	return why
}

func lanRestriction(port int, subnet string) exposure.Restriction {
	return exposure.Restriction{Port: port, Protocol: "tcp", Allow: []string{subnet}}
}

func (rt *Router) lanRestrictionRow(ctx context.Context, port int) (*store.ExposureRestriction, error) {
	rows, err := rt.exposureStore.ListExposureRestrictions(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: lan open: list restrictions: %w", err)
	}
	for _, r := range rows {
		if r.Port == port && r.Protocol == "tcp" {
			return &r, nil
		}
	}
	return nil, nil
}

// lanOpenUnenforceable says why the subnet limit cannot be enforced on a Docker published port, or "".
// ufw never sees those packets, only the DOCKER-USER chain does.
func (rt *Router) lanOpenUnenforceable(ctx context.Context, port int, subnet string) string {
	const lead = "access cannot be limited to your network: "
	if rt.exposure == nil || rt.exposureStore == nil {
		return lead + "host port restrictions are not configured, and ufw does not filter Docker published ports"
	}
	if chain := rt.exposure.ReadChain(ctx); !chain.Readable {
		return lead + chain.Reason
	}
	if _, err := rt.exposure.Plan(lanRestriction(port, subnet)); err != nil {
		return lead + err.Error()
	}
	row, err := rt.lanRestrictionRow(ctx, port)
	if err != nil {
		return lead + "the existing restrictions could not be read"
	}
	if row != nil && !strings.HasPrefix(row.CreatedBy, lanOpenRestrictionOwner) {
		return lead + fmt.Sprintf("port %d already has its own restriction", port)
	}
	return ""
}

// restrictLANOpen stores the restriction (so the reconciler re-asserts it) and applies it now.
func (rt *Router) restrictLANOpen(ctx context.Context, o store.AppLANOpen, subnet string) error {
	if err := rt.exposureStore.SaveExposureRestriction(ctx, store.ExposureRestriction{Port: o.HostPort, Protocol: "tcp", Allow: []string{subnet},
		CreatedBy: lanOpenRestrictionOwner + o.BindAddress, CreatedAt: o.OpenedAt}); err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	if _, err := rt.exposure.Apply(ctx, lanRestriction(o.HostPort, subnet)); err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	return nil
}

// assertLANOpen fails when an unexpired opening should no longer stay open.
func (rt *Router) assertLANOpen(ctx context.Context, o store.AppLANOpen) error {
	if _, err := rt.apps.GetDesiredService(ctx, o.AppName); err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	if o.Unrestricted {
		return rt.assertUnrestrictedLANOpen(ctx, o)
	}
	if rt.exposure == nil || rt.exposureStore == nil {
		return errors.New("api: lan open: restrictions are not configured")
	}
	row, err := rt.lanRestrictionRow(ctx, o.HostPort)
	if err != nil {
		return err
	}
	if row == nil || row.CreatedBy != lanOpenRestrictionOwner+o.BindAddress || len(row.Allow) != 1 {
		return errors.New("api: lan open: the subnet restriction is gone")
	}
	if _, err := rt.exposure.Apply(ctx, lanRestriction(o.HostPort, row.Allow[0])); err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	return nil
}

// assertUnrestrictedLANOpen rechecks every condition that allowed an opening with no subnet limit.
func (rt *Router) assertUnrestrictedLANOpen(ctx context.Context, o store.AppLANOpen) error {
	if !rt.lanOpenUnrestrictedAllowed(ctx) {
		return errors.New("api: lan open: opening without a subnet limit is turned off")
	}
	if rt.exposure == nil || !rt.exposure.Unsupported() {
		return errors.New("api: lan open: this host must enforce a subnet limit")
	}
	if on, err := desktopmode.Mode(osGetenv); on || err != nil {
		return errors.New("api: lan open: not available in the managed VM")
	}
	// A laptop that moved to another network must not stay open there.
	if ip, subnet := privateLANNetwork(); ip != o.BindAddress || subnet != o.Subnet {
		return errors.New("api: lan open: the network changed")
	}
	if rt.containers == nil {
		return nil
	}
	list, err := rt.containers.ListByPrefix(ctx, "")
	if err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	for _, c := range list {
		for _, b := range c.Ports {
			if c.Running && b.HostPort == o.HostPort && (b.HostIP == "" || net.ParseIP(b.HostIP).IsUnspecified()) {
				return errors.New("api: lan open: the port is published on every interface")
			}
		}
	}
	return nil
}

// dropLANRestriction removes this feature's restriction on port, leaving anyone else's alone.
func (rt *Router) dropLANRestriction(ctx context.Context, port int) error {
	if rt.exposure == nil || rt.exposureStore == nil {
		return nil
	}
	row, err := rt.lanRestrictionRow(ctx, port)
	if err != nil || row == nil || !strings.HasPrefix(row.CreatedBy, lanOpenRestrictionOwner) {
		return err
	}
	if err := rt.exposureStore.DeleteExposureRestriction(ctx, port, "tcp"); err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	if err := rt.exposure.Remove(ctx, port, "tcp"); err != nil {
		return fmt.Errorf("api: lan open: %w", err)
	}
	return nil
}

// lanStillPublished is true unless it is certain nothing publishes ip:port any more.
func (rt *Router) lanStillPublished(ctx context.Context, ip string, port int) bool {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil || rt.containers == nil {
		return true
	}
	for _, s := range svcs {
		if s.BindAddress == ip && s.HostPort != nil && *s.HostPort == port {
			return true
		}
	}
	list, err := rt.containers.ListByPrefix(ctx, "")
	if err != nil {
		return true
	}
	for _, c := range list {
		for _, b := range c.Ports {
			if c.Running && b.HostPort == port && b.HostIP == ip {
				return true
			}
		}
	}
	return false
}

// releaseLANRestrictions lifts the restriction of closed openings once their publish is really gone; callers hold lanOpenMu.
func (rt *Router) releaseLANRestrictions(ctx context.Context, st lanOpenStore) error {
	if rt.exposure == nil || rt.exposureStore == nil {
		return nil
	}
	rows, err := rt.exposureStore.ListExposureRestrictions(ctx)
	if err != nil {
		return fmt.Errorf("api: release lan restrictions: %w", err)
	}
	opens, err := st.ListAppLANOpens(ctx)
	if err != nil {
		return fmt.Errorf("api: release lan restrictions: %w", err)
	}
	var errs []error
	for _, r := range rows {
		ip, ours := strings.CutPrefix(r.CreatedBy, lanOpenRestrictionOwner)
		if !ours || slices.ContainsFunc(opens, func(o store.AppLANOpen) bool { return o.HostPort == r.Port }) || rt.lanStillPublished(ctx, ip, r.Port) {
			continue
		}
		errs = append(errs, rt.dropLANRestriction(ctx, r.Port))
	}
	return errors.Join(errs...)
}

// closeLANOpenForDelete closes an app's opening before it is deleted, so no snapshot or leftover keeps it open.
func (rt *Router) closeLANOpenForDelete(ctx context.Context, name string) error {
	st, ok := rt.apps.(lanOpenStore)
	if !ok {
		return nil
	}
	lanOpenMu.Lock()
	defer lanOpenMu.Unlock()
	o, err := st.GetAppLANOpen(ctx, name)
	if err != nil || o == nil {
		return err
	}
	if err := rt.closeLANOpen(ctx, st, *o); err != nil {
		rt.logger.Warn("api: lan open: close before delete failed", slog.String("name", name), slog.String("error", err.Error()))
		return err
	}
	return nil
}
