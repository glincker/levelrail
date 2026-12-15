package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/privateaccess"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// protectPlanTTL is how long a stored plan can still be applied.
	protectPlanTTL = time.Hour
	// defaultProtectConfirmMinutes mirrors the setting default for a router without runtime settings.
	defaultProtectConfirmMinutes = 10
	// protectFactLimit caps how many cached rows one detection reads.
	protectFactLimit = 200
)

// protectBypassPaths are the machine paths that keep working without a sign-in: health probes, the
// token or signature checked hooks and the key set verifiers fetch. Node join uses the agent listener, not this host.
var protectBypassPaths = []string{"/healthz", "/readyz", "/.well-known/jwks.json", "/api/v1/hooks/", "/api/v1/webhooks/"}

func (rt *Router) cloudflareProtectStore() (cloudflarehub.ProtectStore, bool) {
	// ref: d8eb7855ab25
	s, ok := rt.cloudflareInventory.(cloudflarehub.ProtectStore)
	return s, ok
}

// protectTarget resolves the app (or the dashboard) into its hostname and public ports.
func (rt *Router) protectTarget(ctx context.Context, target, app string) (hostname string, ports []int, err error) {
	if target == cloudflarehub.ProtectTargetApp {
		svc, err := rt.apps.GetDesiredService(ctx, app)
		if err != nil {
			return "", nil, err
		}
		if len(svc.Domains) > 0 {
			hostname = svc.Domains[0]
		}
		for _, e := range privateaccess.Public(privateaccess.Exposures([]privateaccess.App{toPrivateApp(*svc)})) {
			if e.Kind != privateaccess.ExposurePort {
				continue
			}
			if p, _, _ := strings.Cut(e.Detail, "/"); p != "" {
				if n, convErr := strconv.Atoi(p); convErr == nil {
					ports = append(ports, n)
				}
			}
		}
		return hostname, ports, nil
	}
	if rt.ingressSettings != nil {
		if s, getErr := rt.ingressSettings.GetIngressSettings(ctx); getErr == nil {
			hostname = s.PrimaryDomain
		}
	}
	if hostname == "" && rt.publicHost != "" && net.ParseIP(rt.publicHost) == nil && !strings.EqualFold(rt.publicHost, "localhost") {
		hostname = rt.publicHost
	}
	if p, ok := dashboardPublicPort(rt.dashboardListenAddr); ok {
		ports = append(ports, p)
	}
	if hostname != "" && rt.ingressBoundPorts != nil {
		httpPort, httpsPort := rt.ingressBoundPorts()
		for _, p := range []int{httpPort, httpsPort} {
			if p > 0 {
				ports = append(ports, p)
			}
		}
	}
	return hostname, ports, nil
}

// dashboardPublicPort returns the dashboard port when it listens on an address the internet can reach.
func dashboardPublicPort(addr string) (int, bool) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 {
		return 0, false
	}
	if listensOnAllInterfaces(addr) {
		return n, true
	}
	if net.ParseIP(host) == nil {
		return 0, false
	}
	return n, privateaccess.Classify(host) == privateaccess.ScopePublic
}

// protectTLS maps the certificate store's view of a hostname to none, self or valid.
func (rt *Router) protectTLS(r *http.Request, hostname string) string {
	if hostname == "" || rt.certs == nil {
		return cloudflarehub.TLSNone
	}
	list, err := rt.certificateStatuses(r)
	if err != nil {
		return cloudflarehub.TLSNone
	}
	for _, c := range list {
		if !strings.EqualFold(c.Domain, hostname) && !containsFold(c.SANs, hostname) {
			continue
		}
		switch c.Kind {
		case certflow.KindInternal, certflow.KindStaging:
			return cloudflarehub.TLSSelf
		case certflow.KindNone:
			return cloudflarehub.TLSNone
		}
		return cloudflarehub.TLSValid
	}
	return cloudflarehub.TLSNone
}

// protectFacts reads the cached Cloudflare state and the stored tunnel; it never calls Cloudflare.
func (rt *Router) protectFacts(r *http.Request, target, app, hostname string, ports []int) cloudflarehub.ProtectFacts {
	ctx := r.Context()
	f := cloudflarehub.ProtectFacts{Target: target, App: app, Hostname: hostname, PublicPorts: ports, TLS: rt.protectTLS(r, hostname)}
	if rt.cloudflareTunnel != nil {
		if s, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(ctx); err == nil {
			f.TunnelConnector = s.Enabled
		}
	}
	inv := rt.cloudflareInventory
	if inv == nil {
		return f
	}
	sc := cloudflareScope()
	if _, total, err := inv.ListHubInventory(ctx, sc, store.HubInventoryFilter{Kind: cloudflarehub.KindTunnels, Limit: 1}); err == nil {
		f.Tunnels = total
	}
	if hostname != "" {
		recs, _, err := inv.ListHubInventory(ctx, sc, store.HubInventoryFilter{Kind: cloudflarehub.KindDNSRecords, Q: hostname, Limit: protectFactLimit})
		if err == nil {
			for _, it := range recs {
				var d struct{ Type, Content string }
				if json.Unmarshal(it.Data, &d) == nil {
					f.DNS = append(f.DNS, cloudflarehub.DNSFact{Name: it.Name, Type: d.Type, Content: d.Content})
				}
			}
		}
	}
	if last, err := inv.LastHubSyncAt(ctx, sc, cloudflarehub.KindAccessApps); err == nil && !last.IsZero() {
		f.AccessChecked = true
		if apps, _, err := inv.ListHubInventory(ctx, sc, store.HubInventoryFilter{Kind: cloudflarehub.KindAccessApps, Limit: protectFactLimit}); err == nil {
			for _, it := range apps {
				var d struct {
					Domain string `json:"domain"`
				}
				if json.Unmarshal(it.Data, &d) == nil && d.Domain != "" {
					f.AccessHosts = append(f.AccessHosts, d.Domain)
				}
			}
		}
	}
	return f
}

func (rt *Router) handleCloudflareProtectStatus(w http.ResponseWriter, r *http.Request) {
	target, app := cloudflarehub.ProtectTargetDashboard, strings.TrimSpace(r.URL.Query().Get("app"))
	if app != "" {
		target = cloudflarehub.ProtectTargetApp
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) {
		return
	}
	hostname, ports, err := rt.protectTarget(r.Context(), target, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare protect target", err)
		return
	}
	st := cloudflarehub.DetectProtect(rt.protectFacts(r, target, app, hostname, ports))
	facts := api.PostureFacts{}
	for _, f := range st.Findings {
		facts.Findings = append(facts.Findings, api.PostureFinding{ID: f.ID, Severity: f.Severity})
	}
	st.Score = core.ScorePosture(r.Context(), facts)
	if ps, ok := rt.cloudflareProtectStore(); ok && hostname != "" {
		if ro, err := ps.LatestHubProtectRollout(r.Context(), cloudflareScope(), hostname); err == nil && ro != nil {
			out := protectRollout(*ro, decodeRolloutState(*ro))
			st.Rollout = &out
		}
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleCloudflareProtectPlan(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.cloudflareProtectStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "protect plans are not available on this control plane")
		return
	}
	in, ok := decodeJSON[cloudflarehub.ProtectPlanInput](w, r, 1<<14)
	if !ok {
		return
	}
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), cloudflarehub.ErrInvalidProtect.Error()+": "))
		return
	}
	_, ports, err := rt.protectTarget(r.Context(), in.Target, in.App)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare protect target", err)
		return
	}
	var bypass []string
	if in.Target == cloudflarehub.ProtectTargetDashboard {
		bypass = protectBypassPaths
	}
	now := time.Now()
	minutes := rt.settingInt(r.Context(), runtimesettings.KeyCloudflareProtectConfirmMinutes, defaultProtectConfirmMinutes)
	plan := cloudflarehub.BuildProtectPlan(store.NewHubID(), in, rt.protectFacts(r, in.Target, in.App, in.Hostname, ports), bypass, minutes)
	steps, err := json.Marshal(plan.Steps)
	if err != nil {
		rt.internalError(w, "api: cloudflare protect plan steps", err)
		return
	}
	sc := cloudflareScope()
	_ = ps.PruneHubProtectPlans(r.Context(), sc, now)
	err = ps.SaveHubProtectPlan(r.Context(), sc, store.HubProtectPlan{ID: plan.PlanID, Target: in.Target, App: in.App, Hostname: in.Hostname, Zone: in.Zone,
		Steps: steps, CreatedAt: now, ExpiresAt: now.Add(protectPlanTTL)})
	if err != nil {
		rt.internalError(w, "api: save cloudflare protect plan", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
