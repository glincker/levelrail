package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/cutoververify"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

const (
	tunnelPublishReason   = "publishes an app on the public internet through a Cloudflare tunnel"
	tunnelUnpublishReason = "takes an app off the public internet"

	publishTunnel = "tunnel"
	publishDirect = "direct"

	reasonNAS          = "nas"
	reasonPrivate      = "private_address"
	reasonPorts        = "nonstandard_ports"
	reasonTunnelReady  = "tunnel_connected"
	reasonPublicServer = "public_address"

	changeDomain = "app_domain"
	changeCert   = "certificate"

	actionInternal = "internal"
)

// tunnelWriteMu serializes read, plan and write of tunnel routes and the published
// list, which are both replaced whole.
var tunnelWriteMu sync.Mutex

// lockTunnelWrites returns an unlock that is safe to call early and again in a defer.
func lockTunnelWrites() func() {
	tunnelWriteMu.Lock()
	return sync.OnceFunc(tunnelWriteMu.Unlock)
}

type tunnelPublishRequest struct {
	// AppID is an app, a static site, or standalone.Scope for a proxied domain.
	AppID            string `json:"app_id"`
	Hostname         string `json:"hostname"`
	TunnelID         string `json:"tunnel_id"`
	DryRun           bool   `json:"dry_run"`
	Overwrite        bool   `json:"overwrite"`
	ReplaceConnector bool   `json:"replace_connector"`
	// PlanHash from the dry run, required to apply; refused when the plan changed since.
	PlanHash string `json:"plan_hash,omitempty"`
}

type tunnelPublishAdvice struct {
	Recommended string `json:"recommended"`
	Reason      string `json:"reason"`
}

type tunnelPublishResponse struct {
	Hostname string              `json:"hostname,omitempty"`
	AppID    string              `json:"app_id"`
	Advice   tunnelPublishAdvice `json:"advice"`
	Manual   bool                `json:"manual,omitempty"`
	Service  string              `json:"service"`
	// Target is where a proxied domain forwards to.
	Target       string                  `json:"target,omitempty"`
	TunnelName   string                  `json:"tunnel_name,omitempty"`
	DryRun       bool                    `json:"dry_run"`
	Changes      []dashboardTunnelChange `json:"changes"`
	NeedsConfirm []string                `json:"needs_confirm,omitempty"`
	PlanHash     string                  `json:"plan_hash,omitempty"`
	CheckResult  string                  `json:"check_result,omitempty"`
}

type tunnelUnpublishRequest struct {
	AppID    string `json:"app_id"`
	Hostname string `json:"hostname"`
	DryRun   bool   `json:"dry_run"`
}

// publishAdvice picks the way to make this server's apps public from what is known about it.
func (rt *Router) publishAdvice(ctx context.Context, hubReady bool) tunnelPublishAdvice {
	tunnel := func(reason string) tunnelPublishAdvice { return tunnelPublishAdvice{publishTunnel, reason} }
	ips := rt.serverPublicIPs(ctx)
	public := slices.ContainsFunc(ips, func(ip string) bool { return publicIPString(ip) })
	switch {
	case hostIsSynology():
		return tunnel(reasonNAS)
	case !public:
		return tunnel(reasonPrivate)
	case !strings.HasSuffix(rt.tunnelServiceURLs().Apps, ":443"):
		return tunnel(reasonPorts)
	case hubReady && rt.runningTunnelID(ctx) != "":
		return tunnel(reasonTunnelReady)
	}
	return tunnelPublishAdvice{publishDirect, reasonPublicServer}
}

func publicIPString(s string) bool {
	ap, err := netip.ParseAddr(s)
	return err == nil && cutoververify.IsPublicAddr(ap)
}

func (rt *Router) publishedHosts(ctx context.Context) ([]store.TunnelPublished, error) {
	if rt.fixit.store == nil {
		return nil, nil
	}
	raw, _, err := rt.fixit.store.GetFixitSetting(ctx, store.TunnelPublishedSettingKey)
	if err != nil || raw == "" {
		return nil, err
	}
	var out []store.TunnelPublished
	return out, json.Unmarshal([]byte(raw), &out)
}

// savePublished replaces the entry for host; a nil entry removes it.
func (rt *Router) savePublished(r *http.Request, host string, entry *store.TunnelPublished) error {
	all, err := rt.publishedHosts(r.Context())
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(e store.TunnelPublished) bool { return e.Hostname == host })
	if entry != nil {
		all = append(all, *entry)
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := rt.setAccessSetting(r.Context(), store.TunnelPublishedSettingKey, string(raw), rt.setupGuideActor(r)); err != nil {
		return err
	}
	rt.nudgeReconciler()
	return nil
}

// publishPlan is everything read before anything is changed.
type publishPlan struct {
	dashboardTunnelPlan
	out    tunnelPublishResponse
	entry  store.TunnelPublished
	domain bool
	// target is a proxied domain's saved upstream, part of what the caller reviewed.
	target string
	prev   *store.TunnelPublished
	unlock func()
}

func (rt *Router) handlePublishThroughTunnel(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tunnelPublishRequest](w, r, attachBodyLimit)
	if !ok {
		return
	}
	req.AppID = strings.TrimSpace(req.AppID)
	if !rt.requirePublishWrite(w, r, req.AppID) {
		return
	}
	ctx := r.Context()
	if err := rt.publishOwnerExists(ctx, req.AppID); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeCloudflareError(w, http.StatusNotFound, "app_not_found", "app not found")
			return
		}
		rt.internalError(w, "api: publish: load app", err)
		return
	}
	req.DryRun = wantsDryRun(r, req.DryRun)
	services := rt.tunnelServiceURLs()
	out := tunnelPublishResponse{AppID: req.AppID, Service: services.Apps, DryRun: req.DryRun, Changes: []dashboardTunnelChange{}}
	hubReady := rt.cloudflareAccountID(ctx) != ""
	out.Advice = rt.publishAdvice(ctx, hubReady)
	// Without a connected account or a hostname there is only advice to give.
	if !hubReady || strings.TrimSpace(req.Hostname) == "" {
		if !req.DryRun {
			writeCloudflareError(w, http.StatusConflict, "not_connected", "connect the Cloudflare account and pass a hostname first")
			return
		}
		out.Manual = true
		writeJSON(w, http.StatusOK, out)
		return
	}
	host, ok := tunnelCheckHostname(req.Hostname)
	if !ok {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "hostname must be a plain domain name such as app.example.com")
		return
	}
	req.Hostname, out.Hostname = host, host
	if rt.cloudflareTunnelSecrets == nil {
		writeError(w, http.StatusNotImplemented, "cloudflare tunnel is not configured on this control plane (no master key set)")
		return
	}
	tc, account, ok := rt.cloudflareTunnelAccountFor(w, r, host, true)
	if !ok {
		return
	}
	unlock := lockTunnelWrites()
	defer unlock()
	p, ok := rt.planPublish(w, r, tc, req, out)
	if !ok {
		return
	}
	p.entry.Account = account
	p.out.PlanHash = tunnelPlanHash(p)
	if req.DryRun {
		unlock()
		writeJSON(w, http.StatusOK, p.out)
		return
	}
	p.unlock = unlock
	if req.PlanHash == "" {
		writeCloudflareError(w, http.StatusBadRequest, "plan_hash_required", "plan_hash is required: update the levelrail CLI to apply this change, or use the dashboard")
		return
	}
	if req.PlanHash != p.out.PlanHash {
		writeCloudflareError(w, http.StatusConflict, "plan_changed", "the plan changed since you reviewed it, review it again")
		return
	}
	if dashboardTunnelUnconfirmed(dashboardTunnelRequest{Overwrite: req.Overwrite, ReplaceConnector: req.ReplaceConnector}, p.out.NeedsConfirm) {
		writeCloudflareError(w, http.StatusConflict, "confirm_required", "this would replace something that exists: "+strings.Join(p.out.NeedsConfirm, ", "))
		return
	}
	if !rt.requireCloudflareGrant(w, r, store.CloudflareActionDNSWrite, store.CloudflareScope{Zone: p.zone.ID, Area: "dns"}) ||
		!rt.requireCloudflareGrant(w, r, store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope(r)) {
		return
	}
	// Switching this server's connector is root only, as on the settings page.
	if p.start && !rt.requireConnectorRoot(w, r) {
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, tunnelPublishReason) {
		return
	}
	rt.applyPublish(w, r, tc, p)
}

// tunnelPlanHash fingerprints the tunnel and every change shown, old values included.
func tunnelPlanHash(p publishPlan) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q %q %q %q", p.resp.TunnelID, p.out.Hostname, p.out.Service, p.out.NeedsConfirm)
	for _, c := range p.out.Changes {
		_, _ = fmt.Fprintf(h, "\n%q %q %q", c.ID, c.Action, c.Detail)
	}
	if p.target != "" {
		_, _ = fmt.Fprintf(h, "\n%q", p.target)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// requirePublishWrite is requireAppWrite plus what each other owner's own routes ask for.
func (rt *Router) requirePublishWrite(w http.ResponseWriter, r *http.Request, id string) bool {
	if !rt.requireAppWrite(w, r, id) {
		return false
	}
	ability, ref := AbilityWrite, staticSiteRef(id)
	if id == standalone.Scope {
		ability, ref = AbilityWriteSensitive, appRef(id)
	}
	denied, err := rt.firstDeniedRef(r, ability, []resourceRef{ref})
	if err != nil {
		rt.internalError(w, "api: publish: authorize", err)
		return false
	}
	if denied != nil {
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "you may not change this domain")
		return false
	}
	return true
}

// publishOwnerExists accepts an app, a static site without a backing app, or the proxied domain scope.
func (rt *Router) publishOwnerExists(ctx context.Context, id string) error {
	err := rt.domainScopeExists(ctx, id)
	if !errors.Is(err, store.ErrServiceNotFound) || id == standalone.Scope {
		return err
	}
	getter, ok := rt.staticSites.(staticSiteGetter)
	if !ok {
		return err
	}
	_, err = getter.GetStaticSite(ctx, id)
	return err
}

// publishHolder is who serves a hostname today.
type publishHolder struct {
	owner string
	// service is true when an app holds it, whose certificate the ingress can switch to an internal one.
	service bool
	proxied *store.StandaloneDomain
}

func (rt *Router) publishHostOwner(ctx context.Context, host string) (publishHolder, error) {
	app, err := rt.attachDomainOwner(ctx, host)
	if err != nil || app != "" {
		return publishHolder{owner: app, service: true}, err
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return publishHolder{}, err
	}
	for _, s := range sites {
		if slices.ContainsFunc(s.Domains, func(d string) bool { return strings.EqualFold(d, host) }) {
			return publishHolder{owner: s.Name}, nil
		}
	}
	st := rt.standaloneStore()
	if st == nil {
		return publishHolder{}, nil
	}
	d, err := st.GetStandaloneDomain(ctx, host)
	if errors.Is(err, store.ErrStandaloneDomainNotFound) {
		return publishHolder{}, nil
	}
	if err != nil {
		return publishHolder{}, err
	}
	return publishHolder{owner: standalone.Scope, proxied: &d}, nil
}

// checkPublishHost refuses a hostname the caller's owner does not hold, and one that would skip a sign-in.
func (rt *Router) checkPublishHost(w http.ResponseWriter, r *http.Request, id, host string) (publishHolder, bool) {
	ctx := r.Context()
	h, err := rt.publishHostOwner(ctx, host)
	if err != nil {
		rt.internalError(w, "api: publish: list domains", err)
		return h, false
	}
	if h.owner == "" {
		// Only an app gets a new hostname here; a site or proxied domain adds it on its own page first.
		_, err := rt.apps.GetDesiredService(ctx, id)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: publish: load app", err)
			return h, false
		}
		if err != nil {
			writeCloudflareError(w, http.StatusNotFound, "domain_not_found", "no static site or proxied domain here serves this hostname, add it first")
			return h, false
		}
		return h, true
	}
	if h.owner != id {
		writeCloudflareError(w, http.StatusConflict, "domain_in_use", "another app or domain already serves this hostname")
		return h, false
	}
	if h.proxied != nil {
		if msg := rt.proxiedPublishRefusal(r, *h.proxied); msg != "" {
			writeCloudflareError(w, http.StatusConflict, "target_refused", msg)
			return h, false
		}
	}
	return h, true
}

// proxiedPublishRefusal checks the saved target again: gates and addresses may have changed since it was saved.
func (rt *Router) proxiedPublishRefusal(r *http.Request, d store.StandaloneDomain) string {
	ctx, domain := r.Context(), d.Domain
	a, _, msg := rt.assessStandalone(r, &d)
	if msg != "" {
		return msg
	}
	if a.ControlPort != nil {
		return fmt.Sprintf("port %d is this server's own %s and is not published from here", a.ControlPort.Port, a.ControlPort.Label)
	}
	t, err := standalone.ParseTarget(d.Target)
	if err != nil {
		return "the saved target is not valid"
	}
	if t.Kind != standalone.KindApp || rt.gate == nil {
		return ""
	}
	const unchecked = "could not check the target against login gated apps, try again"
	gated, err := rt.gate.ListLoginGatedApps(ctx)
	if err != nil {
		return unchecked
	}
	if _, ok := gated[strings.TrimSuffix(t.App, store.CanaryServiceSuffix)]; !ok {
		return ""
	}
	gate, found, err := rt.gate.GetDomainAuthGate(ctx, domain)
	if err != nil {
		return unchecked
	}
	if !found || !gate.Enabled {
		return "the target app has a login gate, add a sign-in to this domain first"
	}
	return ""
}

func (rt *Router) requireConnectorRoot(w http.ResponseWriter, r *http.Request) bool {
	_, _, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: publish: resolve caller", err)
		return false
	}
	if !hasAbility(abilities, AbilityRoot) {
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "starting or switching this server's connector needs root")
		return false
	}
	return true
}

func (rt *Router) planPublish(w http.ResponseWriter, r *http.Request, tc *cloudflarehub.TunnelClient, req tunnelPublishRequest, out tunnelPublishResponse) (publishPlan, bool) {
	ctx := r.Context()
	p := publishPlan{out: out}
	fail := func(msg string, err error) (publishPlan, bool) {
		rt.internalError(w, msg, err)
		return p, false
	}
	zone, ok, err := rt.cloudflareZoneFor(r, req.Hostname)
	if err != nil {
		return fail("api: publish: cloudflare zones", err)
	}
	if !ok {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "no zone of a connected Cloudflare account holds this hostname")
		return p, false
	}
	held, ok := rt.checkPublishHost(w, r, req.AppID, req.Hostname)
	if !ok {
		return p, false
	}
	if held.proxied != nil {
		p.target, p.out.Target = fmt.Sprintf("%+v", *held.proxied), held.proxied.Target
	}
	all, err := tc.List(ctx)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: publish: list tunnels", err)
		return p, false
	}
	short := strings.ToLower(rt.brand.ShortName)
	running := rt.runningTunnelID(ctx)
	tun, err := pickDashboardTunnel(all, strings.TrimSpace(req.TunnelID), running, short+"-apps")
	if err == nil && tun == nil {
		tun, err = pickDashboardTunnel(all, "", "", short+"-dashboard")
	}
	if err != nil {
		rt.cloudflareTunnelError(w, "api: publish: pick tunnel", err)
		return p, false
	}
	p.zone, p.tunnel = zone, tun
	p.resp = dashboardTunnelResponse{Hostname: req.Hostname, Service: p.out.Service, TunnelName: short + "-apps"}
	id := ""
	if tun != nil {
		id, p.resp.TunnelID, p.resp.TunnelName = tun.ID, tun.ID, tun.Name
	}
	recs, err := tc.RecordsAt(ctx, zone.ID, req.Hostname)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: publish: read dns", err)
		return p, false
	}
	p.stale, p.pointed = planDashboardRecords(recs, id)
	// The dashboard URL is not part of publishing an app, so that change is dropped.
	if err := rt.fillDashboardChanges(ctx, &p.dashboardTunnelPlan, id); err != nil {
		return fail("api: publish: plan", err)
	}
	p.out.TunnelName = p.resp.TunnelName
	p.out.Changes = slices.DeleteFunc(p.resp.Changes, func(c dashboardTunnelChange) bool { return c.ID == changeURL })
	p.out.NeedsConfirm = slices.DeleteFunc(p.resp.NeedsConfirm, func(c string) bool { return c == confirmURL || c == confirmPasskeys })

	p.domain = held.owner == req.AppID
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return fail("api: publish: ingress settings", err)
	}
	// A domain the app already had may hold a public certificate, which is verified instead of replaced.
	p.entry = store.TunnelPublished{Hostname: req.Hostname, AppID: req.AppID, ZoneID: zone.ID, Service: p.out.Service,
		InternalCert: !p.domain || !settings.ACMEEnabled}
	// Without a public certificate a held domain cannot be verified, and one behind a tunnel may never get one.
	if p.domain {
		public, err := rt.hasPublicCert(ctx, req.Hostname)
		if err != nil {
			return fail("api: publish: read certificates", err)
		}
		if !public {
			p.entry.InternalCert = true
		} else if !held.service {
			p.entry.InternalCert = false
		}
	}
	if p.prev, err = rt.publishedEntry(ctx, req.Hostname); err != nil {
		return fail("api: publish: read published", err)
	}
	// A retry sees the domain we added, so the first run's certificate choice stands.
	if p.prev != nil && p.prev.AppID == req.AppID {
		p.entry.InternalCert = p.prev.InternalCert
	}
	domainAction, certAction := actionCreate, actionInternal
	if p.domain {
		domainAction = actionKeep
	}
	if !p.entry.InternalCert {
		certAction = actionKeep
	}
	p.out.Changes = append(p.out.Changes,
		dashboardTunnelChange{ID: changeDomain, Action: domainAction, Detail: req.Hostname},
		dashboardTunnelChange{ID: changeCert, Action: certAction})
	return p, true
}

func (rt *Router) applyPublish(w http.ResponseWriter, r *http.Request, tc *cloudflarehub.TunnelClient, p publishPlan) {
	ctx := r.Context()
	host, app := p.entry.Hostname, p.entry.AppID
	prev := p.prev
	if p.tunnel == nil {
		tun, err := tc.Create(ctx, p.resp.TunnelName)
		rt.auditCloudflareTunnel(r, "cloudflare.tunnel.create", tun.ID, p.resp.TunnelName, err)
		if err != nil {
			rt.cloudflareTunnelError(w, "api: publish: create tunnel", err)
			return
		}
		p.tunnel = &tun
		hubInvTunnels(r, cloudflareHubLayer)
	}
	p.entry.TunnelID = p.tunnel.ID
	// Kept from an earlier publish, so running it again does not forget what it created.
	// Another owner's domain is not ours to remove later.
	p.entry.MadeDomain = !p.domain || (prev != nil && prev.MadeDomain && prev.AppID == app)
	p.entry.MadeRoute = !hasTunnelHostname(*p.tunnel, host) || (prev != nil && prev.MadeRoute)
	p.entry.MadeDNS = !p.pointed || (prev != nil && prev.MadeDNS)
	// Saved first: the certificate choice must be in place before the domain is added.
	if err := rt.savePublished(r, host, &p.entry); err != nil {
		rt.internalError(w, "api: publish: save", err)
		return
	}
	fail := func(msg string, err error) {
		rt.auditCloudflareTunnel(r, "cloudflare.tunnel.publish", p.tunnel.ID, host, err)
		rt.cloudflareTunnelError(w, msg, err)
	}
	if !p.domain {
		if code, msg := rt.editAppDomainsInternal(r, app, map[string]any{"add": []string{host}, "dns": dnsModeOff}); code != http.StatusOK {
			writeCloudflareError(w, code, "app_domain", msg)
			return
		}
	}
	route := domainAttachTunnelRoute{TunnelID: p.tunnel.ID, Hostname: host, Service: p.entry.Service,
		Origin: &cloudflarehub.OriginSettings{ServerName: host, HostHeader: host, NoTLSVerify: p.entry.InternalCert}}
	if _, ok := rt.attachTunnelRoute(w, r, tc, *p.tunnel, route); !ok {
		return
	}
	if len(p.stale) > 0 || !p.pointed {
		p.resp.Hostname = host
		if err := rt.writeDashboardRecord(w, r, p.dashboardTunnelPlan); err != nil {
			if !errors.Is(err, errDashboardAnswered) {
				fail("api: publish: dns record", err)
			}
			return
		}
	}
	if p.start {
		if err := rt.storeLocalConnector(ctx, tc.Token, p.tunnel.ID); err != nil {
			fail("api: publish: start connector", err)
			return
		}
	}
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.publish", p.tunnel.ID, host, nil)
	// Waiting for DNS can be slow and changes nothing.
	p.unlock()
	p.out.CheckResult = waitForHostname(ctx, host)
	writeJSON(w, http.StatusOK, p.out)
}

func (rt *Router) publishedEntry(ctx context.Context, host string) (*store.TunnelPublished, error) {
	all, err := rt.publishedHosts(ctx)
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(all, func(e store.TunnelPublished) bool { return e.Hostname == host }); i >= 0 {
		return &all[i], nil
	}
	return nil, nil
}

func hasTunnelHostname(t cloudflarehub.Tunnel, host string) bool {
	return slices.ContainsFunc(t.Hostnames, func(h cloudflarehub.TunnelHostname) bool { return strings.EqualFold(h.Hostname, host) })
}

// handleUnpublishFromTunnel removes only what publishing this hostname created.
func (rt *Router) handleUnpublishFromTunnel(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tunnelUnpublishRequest](w, r, attachBodyLimit)
	if !ok {
		return
	}
	req.AppID = strings.TrimSpace(req.AppID)
	if !rt.requirePublishWrite(w, r, req.AppID) {
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Hostname))
	defer lockTunnelWrites()()
	entry, err := rt.publishedEntry(r.Context(), host)
	if err != nil {
		rt.internalError(w, "api: unpublish: read published", err)
		return
	}
	if entry == nil || entry.AppID != req.AppID {
		writeCloudflareError(w, http.StatusNotFound, "not_published", "this hostname was not published from here")
		return
	}
	// The hostname may have moved since; taking it offline needs write on whoever serves it now.
	held, err := rt.publishHostOwner(r.Context(), host)
	if err != nil {
		rt.internalError(w, "api: unpublish: list domains", err)
		return
	}
	if held.owner != "" && held.owner != req.AppID && !rt.requirePublishWrite(w, r, held.owner) {
		return
	}
	out := tunnelPublishResponse{Hostname: host, AppID: req.AppID, Service: entry.Service, DryRun: wantsDryRun(r, req.DryRun), Changes: []dashboardTunnelChange{}}
	for _, c := range []struct {
		id   string
		made bool
	}{{changeRoute, entry.MadeRoute}, {changeDNS, entry.MadeDNS}, {changeDomain, entry.MadeDomain}} {
		action := actionKeep
		if c.made {
			action = "remove"
		}
		out.Changes = append(out.Changes, dashboardTunnelChange{ID: c.id, Action: action, Detail: host})
	}
	if out.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !rt.requireCloudflareGrant(w, r, store.CloudflareActionDNSWrite, store.CloudflareScope{Zone: entry.ZoneID, Area: "dns"}) ||
		!rt.requireCloudflareGrant(w, r, store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope(r)) ||
		!rt.requireHubStepUp(w, r, hubProviderCloudflare, true, tunnelUnpublishReason) {
		return
	}
	if !rt.removePublished(w, r, *entry) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) removePublished(w http.ResponseWriter, r *http.Request, entry store.TunnelPublished) bool {
	ctx := r.Context()
	fail := func(msg string, err error) bool {
		rt.auditCloudflareTunnel(r, "cloudflare.tunnel.unpublish", entry.TunnelID, entry.Hostname, err)
		rt.cloudflareTunnelError(w, msg, err)
		return false
	}
	if entry.MadeDNS {
		var resp domainDetachResponse
		c, zref, del, ok := rt.detachDNSPlan(w, r, entry.Hostname, false, false, &resp)
		if !ok {
			return false
		}
		// Only the tunnel record Levelrail wrote; anything repointed since stays.
		del = slices.DeleteFunc(del, func(d cloudflarehub.DNSRecord) bool {
			return d.Type != "CNAME" || !strings.EqualFold(d.Content, entry.TunnelID+tunnelCNAMESuffix)
		})
		if c != nil && len(del) > 0 {
			plan := cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{}, Update: []cloudflarehub.DNSChange{}, Delete: del}
			if errs := rt.applyCloudflareDNSPlan(r, c, zref, plan); len(errs) > 0 {
				return fail("api: unpublish: dns record", errors.New(errs[0].Error))
			}
			cloudflareHubLayer.invalidateTree(hubAPIBase + "/zones/" + zref.ID + "/dns")
		}
	}
	if entry.MadeRoute {
		tc, ok := rt.cloudflareTunnelClientByID(w, r, entry.Account)
		if !ok {
			return false
		}
		if err := removeTunnelRoute(ctx, tc, entry); err != nil {
			return fail("api: unpublish: tunnel route", err)
		}
		hubInvTunnels(r, cloudflareHubLayer)
	}
	if entry.MadeDomain {
		code, msg := rt.editAppDomainsInternal(r, entry.AppID, map[string]any{"remove": []string{entry.Hostname}, "dns": dnsModeOff})
		if code != http.StatusOK && code != http.StatusNotFound {
			writeCloudflareError(w, code, "app_domain", msg)
			return false
		}
	}
	if err := rt.savePublished(r, entry.Hostname, nil); err != nil {
		rt.internalError(w, "api: unpublish: save", err)
		return false
	}
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.unpublish", entry.TunnelID, entry.Hostname, nil)
	return true
}

// removeTunnelRoute drops the one route, keeping the others and their settings.
func removeTunnelRoute(ctx context.Context, tc *cloudflarehub.TunnelClient, entry store.TunnelPublished) error {
	tun, err := tc.Get(ctx, entry.TunnelID)
	if errors.Is(err, cloudflarehub.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	want := []cloudflarehub.HostnameRoute{}
	for _, h := range tun.Hostnames {
		if !strings.EqualFold(h.Hostname, entry.Hostname) || h.Service != entry.Service {
			want = append(want, cloudflarehub.HostnameRoute{Hostname: h.Hostname, Service: h.Service, Path: h.Path})
		}
	}
	plan, err := tc.PlanHostnames(ctx, tun.ID, want, false)
	if err != nil {
		return err
	}
	_, err = tc.ApplyHostnames(ctx, plan)
	return err
}

type tunnelPublishedList struct {
	Published []store.TunnelPublished `json:"published"`
}

// handleListPublished answers for one app; it needs the same per-app access as publishing.
func (rt *Router) handleListPublished(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("orphaned") == "true" {
		rt.handleListOrphaned(w, r)
		return
	}
	app := strings.TrimSpace(r.URL.Query().Get("app_id"))
	if !rt.requirePublishWrite(w, r, app) {
		return
	}
	all, err := rt.publishedHosts(r.Context())
	if err != nil {
		rt.internalError(w, "api: published: read", err)
		return
	}
	out := tunnelPublishedList{Published: []store.TunnelPublished{}}
	for _, e := range all {
		if e.AppID == app {
			if !mayUseAddedAccounts(r.Context()) {
				e.Account = ""
			}
			out.Published = append(out.Published, e)
		}
	}
	writeJSON(w, http.StatusOK, out)
}
