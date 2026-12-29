package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/certfallback"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/reachability"
	"github.com/glincker/levelrail/internal/store"
)

// Address sources of the router forwarding values.
const (
	lanSourceSetting  = "setting"
	lanSourceDetected = "detected"
)

type reachPortResult struct {
	Port   int    `json:"port"`
	Result string `json:"result"`
}

type reachCheckResource struct {
	Configured bool              `json:"configured"`
	Ports      []reachPortResult `json:"ports"`
	Error      string            `json:"error,omitempty"`
	CheckedAt  time.Time         `json:"checked_at"`
}

type forwardingRow struct {
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	ExternalPort    int    `json:"external_port"`
	InternalAddress string `json:"internal_address,omitempty"`
	InternalPort    int    `json:"internal_port"`
}

type forwardingResource struct {
	Rows          []forwardingRow `json:"rows"`
	AddressSource string          `json:"address_source,omitempty"`
	DSM           bool            `json:"dsm,omitempty"`
}

// publicPorts are the ports visitors use from outside, not the listen ports.
func (rt *Router) publicPorts(ctx context.Context) (httpPort, httpsPort int) {
	// ref: d9b4056bdacf
	httpsPort = defaultDoctorHTTPSPort
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil && s.PublicHTTPSPort > 0 {
		httpsPort = s.PublicHTTPSPort
	}
	return defaultDoctorHTTPPort, httpsPort
}

// listenPorts are the ports the ingress really bound, else the configured ones.
func (rt *Router) listenPorts() (httpPort, httpsPort int) {
	httpPort, httpsPort = rt.doctorHTTPPort, rt.doctorHTTPSPort
	if rt.ingressBoundPorts != nil {
		h, s := rt.ingressBoundPorts()
		if h > 0 {
			httpPort = h
		}
		if s > 0 {
			httpsPort = s
		}
	}
	if httpPort == 0 {
		httpPort = defaultDoctorHTTPPort
	}
	if httpsPort == 0 {
		httpsPort = defaultDoctorHTTPSPort
	}
	return httpPort, httpsPort
}

func (rt *Router) outsideReachCheck(ctx context.Context, opt reachability.DialbackOptions) reachCheckResource {
	httpPort, httpsPort := rt.publicPorts(ctx)
	out := reachCheckResource{CheckedAt: time.Now().UTC()}
	url, allowPrivate := rt.reachabilitySettings(ctx)
	out.Configured = url != ""
	var res reachability.DialbackResult
	if out.Configured {
		opt.AllowPrivate = allowPrivate
		var err error
		if res, err = reachability.Dialback(ctx, url, []int{httpPort, httpsPort}, opt); err != nil {
			out.Error = err.Error()
		}
	}
	probed := []reachability.PortReport{
		{Target: reachability.Target{Port: httpPort}, Listening: true, External: reachability.ExternalNotChecked},
		{Target: reachability.Target{Port: httpsPort}, Listening: true, External: reachability.ExternalNotChecked},
	}
	if out.Configured {
		reachability.ApplyDialback(probed, res)
	}
	for _, p := range probed {
		out.Ports = append(out.Ports, reachPortResult{Port: p.Port, Result: p.External})
	}
	return out
}

// handleCheckIngressReach asks the dial-back service, on request only, whether
// the public web ports answer from the internet.
func (rt *Router) handleCheckIngressReach(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rt.outsideReachCheck(r.Context(), defaultReachabilityDeps().dialback))
}

// forwardAddress is the saved or detected LAN address, "" when it would be a
// container's own address.
func (rt *Router) forwardAddress(ctx context.Context, inContainer bool) (ip, source string) {
	auto := true
	if rt.runtimeSettings != nil {
		ip, auto = rt.lanAddress(ctx)
	} else {
		ip, _ = privateLANNetwork()
	}
	if !auto {
		return ip, lanSourceSetting
	}
	a, err := netip.ParseAddr(ip)
	if err != nil || (inContainer && dockerBridgeRange.Contains(a)) {
		return "", ""
	}
	return ip, lanSourceDetected
}

// handleGetIngressForwarding returns the values to type into a router. It
// changes nothing on the router or the host.
func (rt *Router) handleGetIngressForwarding(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ip, source := rt.forwardAddress(ctx, dockerguard.RunningInContainer())
	publicHTTP, publicHTTPS := rt.publicPorts(ctx)
	listenHTTP, listenHTTPS := rt.listenPorts()
	// A loopback-only ingress cannot be a forwarding target.
	if host, _, err := net.SplitHostPort(rt.ingressHTTPSListenAddr); err == nil {
		if a, err := netip.ParseAddr(host); err == nil && a.IsLoopback() {
			ip, source = "", ""
		}
	}
	writeJSON(w, http.StatusOK, forwardingResource{
		AddressSource: source, DSM: hostIsSynology(),
		Rows: []forwardingRow{
			{Name: "web", Protocol: "TCP", ExternalPort: publicHTTP, InternalAddress: ip, InternalPort: listenHTTP},
			{Name: "secure_web", Protocol: "TCP", ExternalPort: publicHTTPS, InternalAddress: ip, InternalPort: listenHTTPS},
		},
	})
}

// readPublicCerts lists names holding a public certificate.
func (rt *Router) readPublicCerts(ctx context.Context) (map[string]bool, error) {
	st, ok := rt.certs.(certfallback.Store)
	if !ok {
		return nil, nil
	}
	return certfallback.PublicHosts(ctx, st)
}

// publicCertSet is for display: unreadable means none. Anything that turns verification off uses hasPublicCert.
func (rt *Router) publicCertSet(ctx context.Context) map[string]bool {
	hosts, err := rt.readPublicCerts(ctx)
	if err != nil {
		rt.logger.WarnContext(ctx, "api: domain reach: read certificates", "error", err.Error())
	}
	return hosts
}

func (rt *Router) hasPublicCert(ctx context.Context, host string) (bool, error) {
	hosts, err := rt.readPublicCerts(ctx)
	if err != nil {
		rt.logger.WarnContext(ctx, "api: read certificates", "error", err.Error())
		return false, err
	}
	return certfallback.Covers(hosts, host), nil
}

// annotateDomainReach sets each owned row's reach mode, source and reason.
func (rt *Router) annotateDomainReach(ctx context.Context, rows []domainResource) {
	if rt.domainReach == nil {
		return
	}
	list, err := rt.domainReach.ListDomainReach(ctx)
	if err != nil {
		rt.logger.WarnContext(ctx, "api: list domains: reach", "error", err.Error())
		return
	}
	stored := make(map[string]store.DomainReach, len(list))
	for _, r := range list {
		stored[strings.ToLower(r.Domain)] = r
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		rt.logger.WarnContext(ctx, "api: list domains: reach settings", "error", err.Error())
		return
	}
	var custom map[string]bool
	if rt.domainTLSCert != nil {
		if custom, err = rt.customTLSCertDomains(ctx); err != nil {
			rt.logger.WarnContext(ctx, "api: list domains: reach certificates", "error", err.Error())
			return
		}
	}
	public := rt.publicCertSet(ctx)
	for i := range rows {
		if rows[i].Automatic || rows[i].Kind == domainKindCloudflare {
			continue
		}
		name := strings.ToLower(rows[i].Domain)
		row := stored[name]
		row.Domain = rows[i].Domain
		blocked := ""
		switch {
		case s.TLSTerminatedUpstream:
			blocked = domainreach.ReasonUpstreamTLS
		case custom[rows[i].Domain]:
			blocked = domainreach.ReasonCustomCert
		}
		res := reachResource(row, blocked, public[name])
		rows[i].ReachMode, rows[i].ReachSource = res.Mode, res.Source
		rows[i].ReachReason, rows[i].ReachSuggestion = res.Reason, res.Suggestion
	}
}
