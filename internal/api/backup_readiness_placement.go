package api

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultReadinessLookupSeconds = 3
	readinessLookupCachePrefix    = "backup-target-host:"
)

// readinessLocalNets lists this server's own addresses and the subnets of its container and VM bridges.
var readinessLocalNets = func() (own []net.IP, bridges []*net.IPNet, err error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, err
	}
	for _, i := range ifaces {
		addrs, err := i.Addrs()
		if err != nil {
			return nil, nil, err
		}
		bridge := slices.ContainsFunc([]string{"docker", "br-", "cni", "flannel", "cali", "virbr", "podman", "lxcbr", "lxdbr", "incusbr"},
			func(p string) bool { return strings.HasPrefix(i.Name, p) })
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				own = append(own, n.IP)
				if bridge {
					bridges = append(bridges, n)
				}
			}
		}
	}
	return own, bridges, nil
}

// endpointHost extracts the host of a network backup endpoint.
func endpointHost(endpoint string) string {
	// ref: f57823bc3f61
	raw := strings.TrimPrefix(strings.TrimPrefix(endpoint, store.SFTPEndpointScheme), store.WebDAVEndpointScheme)
	raw = strings.TrimPrefix(raw, store.AzureEndpointScheme)
	if !strings.Contains(raw, "://") {
		raw = "tcp://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

func hostOfAddress(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		addr = h
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(addr, "[]"), "."))
}

// remoteProver holds what is known to be this install; anything it cannot rule out is not remote.
type remoteProver struct {
	rt      *Router
	names   []string
	ips     []net.IP
	bridges []*net.IPNet
}

func (rt *Router) newRemoteProver(ctx context.Context) (*remoteProver, error) {
	p := &remoteProver{rt: rt}
	own, bridges, err := readinessLocalNets()
	if err != nil {
		return nil, err
	}
	p.ips, p.bridges = own, bridges
	for _, s := range rt.serverPublicIPs(ctx) {
		p.ips = append(p.ips, net.ParseIP(s))
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		return nil, err
	}
	for d := range owners {
		p.names = append(p.names, strings.ToLower(d))
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return nil, err
	}
	p.names = append(p.names, strings.ToLower(settings.PrimaryDomain), hostOfAddress(rt.publicHost))
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		for _, a := range []string{n.Address, n.MeshAddress} {
			h := hostOfAddress(a)
			if h == "" {
				continue
			}
			p.names = append(p.names, h)
			if ip := net.ParseIP(h); ip != nil {
				p.ips = append(p.ips, ip)
				continue
			}
			resolved := p.resolve(ctx, h)
			if len(resolved) == 0 {
				p.rt.logger.Debug("api: backup readiness: node address did not resolve", slog.String("node", n.ID))
			}
			p.ips = append(p.ips, resolved...)
		}
	}
	return p, nil
}

// resolve answers from the short domain check cache, bounded by the request's lookup budget.
func (p *remoteProver) resolve(ctx context.Context, host string) []net.IP {
	key := readinessLookupCachePrefix + host
	res, ok := p.rt.domainChecks.get(key)
	if !ok {
		if ctx.Err() != nil {
			return nil
		}
		hosts, err := p.rt.lookupHost(ctx, host)
		if err != nil {
			hosts = nil
		}
		res = domainCheckResult{resolvedHosts: hosts, at: time.Now()}
		p.rt.domainChecks.set(key, res)
	}
	out := make([]net.IP, 0, len(res.resolvedHosts))
	for _, h := range res.resolvedHosts {
		out = append(out, net.ParseIP(h))
	}
	return out
}

func (p *remoteProver) remoteIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsLinkLocalMulticast() {
		return false
	}
	if slices.ContainsFunc(p.ips, ip.Equal) {
		return false
	}
	return !slices.ContainsFunc(p.bridges, func(n *net.IPNet) bool { return n.Contains(ip) })
}

func (p *remoteProver) remote(ctx context.Context, endpoint string) bool {
	// An empty endpoint is the provider's own hosted service.
	if endpoint == "" {
		return true
	}
	host := endpointHost(endpoint)
	if ip := net.ParseIP(host); ip != nil {
		return p.remoteIP(ip)
	}
	// Single label and local suffixes name containers or this machine.
	if !strings.Contains(host, ".") {
		return false
	}
	for _, s := range []string{".localhost", ".local", ".internal"} {
		if strings.HasSuffix(host, s) {
			return false
		}
	}
	for _, n := range p.names {
		if n != "" && (host == n || strings.HasPrefix(n, "*.") && strings.HasSuffix(host, n[1:])) {
			return false
		}
	}
	ips := p.resolve(ctx, host)
	return len(ips) > 0 && !slices.ContainsFunc(ips, func(ip net.IP) bool { return !p.remoteIP(ip) })
}

// readinessTargets describes each target; all lookups share one deadline so the request cannot hang.
func (rt *Router) readinessTargets(ctx context.Context, list []store.BackupTarget) map[string]readinessTarget {
	budget := time.Duration(envInt("APP_BACKUP_READINESS_LOOKUP_TIMEOUT_SECONDS", defaultReadinessLookupSeconds)) * time.Second
	lctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	out := make(map[string]readinessTarget, len(list))
	var prover *remoteProver
	if len(list) > 0 {
		p, err := rt.newRemoteProver(lctx)
		if err != nil {
			rt.logger.Warn("api: backup readiness: cannot prove any target is remote", slog.String("error", err.Error()))
		}
		prover = p
	}
	for _, t := range list {
		rtg := readinessTarget{known: true, endpoint: t.Endpoint}
		if drillable(t.Endpoint) && prover != nil {
			rtg.remote = prover.remote(lctx, rt.provableEndpoint(lctx, t.Endpoint))
		}
		out[t.ID] = rtg
	}
	return out
}

// provableEndpoint swaps a share reference for the NAS host so off server placement can be proven.
func (rt *Router) provableEndpoint(ctx context.Context, endpoint string) string {
	id, ok := strings.CutPrefix(endpoint, store.ShareEndpointScheme)
	if !ok {
		return endpoint
	}
	share, err := rt.networkShares.GetNetworkShare(ctx, id)
	if err != nil {
		// A single label never proves remote.
		return "nfs://unknown"
	}
	return "nfs://" + net.JoinHostPort(share.Host, "2049")
}
