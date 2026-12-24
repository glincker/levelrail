package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	dashboardTunnelReason = "puts the dashboard sign-in page on the public internet through a Cloudflare tunnel"

	confirmDNSRecord = "dns_record"
	confirmRoute     = "route"
	confirmConnector = "connector"
	confirmURL       = "dashboard_url"
	confirmPasskeys  = "passkey_reset"

	changeTunnel    = "tunnel"
	changeRoute     = "route"
	changeDNS       = "dns_record"
	changeConnector = "connector"
	changeURL       = "dashboard_url"

	actionCreate  = "create"
	actionKeep    = "keep"
	actionReplace = "replace"
	actionStart   = "start"
)

type dashboardTunnelRequest struct {
	Hostname         string `json:"hostname"`
	TunnelID         string `json:"tunnel_id"`
	DryRun           bool   `json:"dry_run"`
	Overwrite        bool   `json:"overwrite"`
	ReplaceConnector bool   `json:"replace_connector"`
	// AcceptPasskeyReset confirms that passkeys bound to the current host stop working.
	AcceptPasskeyReset bool `json:"accept_passkey_reset"`
}

type dashboardTunnelChange struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

type dashboardTunnelResponse struct {
	Hostname     string                  `json:"hostname"`
	Service      string                  `json:"service"`
	TunnelID     string                  `json:"tunnel_id,omitempty"`
	TunnelName   string                  `json:"tunnel_name"`
	DryRun       bool                    `json:"dry_run"`
	Changes      []dashboardTunnelChange `json:"changes"`
	NeedsConfirm []string                `json:"needs_confirm,omitempty"`
	// URLSet and CheckResult report the check made after applying.
	URLSet      bool   `json:"url_set,omitempty"`
	CheckResult string `json:"check_result,omitempty"`
	// PasskeyWarning says which passkeys the new URL would strand.
	PasskeyWarning string `json:"passkey_warning,omitempty"`
}

// dashboardTunnelPlan is everything read before anything is changed.
type dashboardTunnelPlan struct {
	resp    dashboardTunnelResponse
	zone    cloudflarehub.Zone
	tunnel  *cloudflarehub.Tunnel
	stale   []cloudflarehub.DNSRecord
	pointed bool
	routed  bool
	start   bool
}

// runningTunnelID is the tunnel the built-in connector is switched on for, empty when off or unknown.
func (rt *Router) runningTunnelID(ctx context.Context) string {
	settings, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(ctx)
	reader, ok := rt.cloudflareTunnelSecrets.(tunnelTokenReader)
	if err != nil || !settings.Enabled || !ok {
		return ""
	}
	token, err := reader.Resolve(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey)
	if err != nil {
		return ""
	}
	return tunnelTokenID(token)
}

// pickDashboardTunnel is the named tunnel, else the running or same named managed one; nil means create.
func pickDashboardTunnel(all []cloudflarehub.Tunnel, id, running, name string) (*cloudflarehub.Tunnel, error) {
	find := func(match func(cloudflarehub.Tunnel) bool) *cloudflarehub.Tunnel {
		if i := slices.IndexFunc(all, match); i >= 0 {
			return &all[i]
		}
		return nil
	}
	if id != "" {
		t := find(func(t cloudflarehub.Tunnel) bool { return t.ID == id })
		if t == nil {
			return nil, cloudflarehub.ErrNotFound
		}
		if !t.Managed {
			return nil, cloudflarehub.ErrNotManaged
		}
		return t, nil
	}
	if t := find(func(t cloudflarehub.Tunnel) bool { return t.Managed && t.ID == running }); t != nil {
		return t, nil
	}
	return find(func(t cloudflarehub.Tunnel) bool { return t.Managed && t.Name == name }), nil
}

// planDashboardRecords splits the records at the hostname into already right and in the way.
func planDashboardRecords(recs []cloudflarehub.DNSRecord, tunnelID string) (stale []cloudflarehub.DNSRecord, pointed bool) {
	for _, r := range recs {
		if !slices.Contains([]string{"A", "AAAA", "CNAME"}, r.Type) {
			continue
		}
		if tunnelID != "" && r.Type == "CNAME" && strings.EqualFold(r.Content, tunnelID+tunnelCNAMESuffix) {
			pointed = true
			continue
		}
		stale = append(stale, r)
	}
	return stale, pointed
}

func (rt *Router) planDashboardTunnel(w http.ResponseWriter, r *http.Request, tc *cloudflarehub.TunnelClient, req dashboardTunnelRequest) (dashboardTunnelPlan, bool) {
	ctx := r.Context()
	var p dashboardTunnelPlan
	service := rt.tunnelServiceURLs().Dashboard
	if service == "" {
		writeCloudflareError(w, http.StatusConflict, "dashboard_loopback", "the dashboard listens on loopback only, so the connector cannot reach it: change its listen address first")
		return p, false
	}
	zones, _, err := rt.visibleCloudflareZones(r, "dns")
	if err != nil {
		rt.internalError(w, "api: dashboard tunnel: cloudflare zones", err)
		return p, false
	}
	zone, ok := matchCloudflareZone(req.Hostname, zones)
	if !ok {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "no zone of the connected Cloudflare account holds this hostname")
		return p, false
	}
	owner, err := rt.attachDomainOwner(ctx, req.Hostname)
	if err != nil {
		rt.internalError(w, "api: dashboard tunnel: list domains", err)
		return p, false
	}
	if owner != "" {
		writeCloudflareError(w, http.StatusConflict, "domain_in_use", "an app already serves this hostname")
		return p, false
	}
	all, err := tc.List(ctx)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: dashboard tunnel: list tunnels", err)
		return p, false
	}
	name := strings.ToLower(rt.brand.ShortName) + "-dashboard"
	tun, err := pickDashboardTunnel(all, strings.TrimSpace(req.TunnelID), rt.runningTunnelID(ctx), name)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: dashboard tunnel: pick tunnel", err)
		return p, false
	}
	p.zone, p.tunnel = zone, tun
	p.resp = dashboardTunnelResponse{Hostname: req.Hostname, Service: service, TunnelName: name, DryRun: req.DryRun}
	id := ""
	if tun != nil {
		id, p.resp.TunnelID, p.resp.TunnelName = tun.ID, tun.ID, tun.Name
	}
	recs, err := tc.RecordsAt(ctx, zone.ID, req.Hostname)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: dashboard tunnel: read dns", err)
		return p, false
	}
	p.stale, p.pointed = planDashboardRecords(recs, id)
	if err := rt.fillDashboardChanges(ctx, &p, id); err != nil {
		rt.internalError(w, "api: dashboard tunnel: check connector", err)
		return p, false
	}
	return p, true
}

func (rt *Router) fillDashboardChanges(ctx context.Context, p *dashboardTunnelPlan, id string) error {
	add := func(change, action, detail string) {
		p.resp.Changes = append(p.resp.Changes, dashboardTunnelChange{ID: change, Action: action, Detail: detail})
	}
	confirm := func(code string) { p.resp.NeedsConfirm = append(p.resp.NeedsConfirm, code) }
	host, service := p.resp.Hostname, p.resp.Service

	if p.tunnel == nil {
		add(changeTunnel, actionCreate, p.resp.TunnelName)
	} else {
		add(changeTunnel, actionKeep, p.tunnel.Name)
	}
	action, detail := actionCreate, host+" -> "+service
	if p.tunnel != nil {
		var old []string
		same := true
		// Applying replaces every rule of the hostname, path rules included.
		for _, h := range p.tunnel.Hostnames {
			if strings.EqualFold(h.Hostname, host) {
				old = append(old, strings.TrimSpace(h.Path+" "+h.Service))
				same = same && h.Path == "" && h.Service == service
			}
		}
		switch {
		case len(old) == 0:
		case same:
			action, p.routed = actionKeep, true
		default:
			action, detail = actionReplace, strings.Join(old, ", ")+" -> "+service
			confirm(confirmRoute)
		}
	}
	add(changeRoute, action, detail)

	switch {
	case len(p.stale) > 0:
		old := make([]string, len(p.stale))
		for i, rec := range p.stale {
			old[i] = rec.Type + " " + rec.Content
		}
		add(changeDNS, actionReplace, strings.Join(old, ", "))
		confirm(confirmDNSRecord)
	case p.pointed:
		add(changeDNS, actionKeep, host)
	default:
		add(changeDNS, actionCreate, "CNAME "+host)
	}

	other, err := rt.runsOtherTunnel(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case other:
		p.start = true
		add(changeConnector, actionReplace, "")
		confirm(confirmConnector)
	case id != "" && rt.runningTunnelID(ctx) == id:
		add(changeConnector, actionKeep, "")
	default:
		p.start = true
		add(changeConnector, actionStart, "")
	}
	return rt.planDashboardURL(ctx, p)
}

// planDashboardURL lists the dashboard URL change, made only once the new address passes the check.
func (rt *Router) planDashboardURL(ctx context.Context, p *dashboardTunnelPlan) error {
	if rt.ingressSettings == nil {
		return nil
	}
	current, err := rt.ingressSettings.GetDashboardURL(ctx)
	if err != nil {
		return err
	}
	next := "https://" + p.resp.Hostname
	action, detail := actionCreate, next
	switch {
	case strings.EqualFold(current, next):
		action = actionKeep
	case current != "":
		action, detail = actionReplace, current+" -> "+next
		p.resp.NeedsConfirm = append(p.resp.NeedsConfirm, confirmURL)
	}
	p.resp.Changes = append(p.resp.Changes, dashboardTunnelChange{ID: changeURL, Action: action, Detail: detail})
	if action == actionKeep {
		return nil
	}
	warning, err := rt.passkeyURLWarning(ctx, next)
	if err != nil {
		return err
	}
	if warning != "" {
		p.resp.PasskeyWarning = warning
		p.resp.NeedsConfirm = append(p.resp.NeedsConfirm, confirmPasskeys)
	}
	return nil
}

func dashboardTunnelUnconfirmed(req dashboardTunnelRequest, needs []string) bool {
	return slices.ContainsFunc(needs, func(code string) bool {
		switch code {
		case confirmConnector:
			return !req.ReplaceConnector
		case confirmPasskeys:
			return !req.AcceptPasskeyReset
		}
		return !req.Overwrite
	})
}

// handleDashboardTunnel routes a public hostname to the dashboard: tunnel, route, DNS record, connector,
// then saves the dashboard URL once the address is proven to reach this instance over https.
func (rt *Router) handleDashboardTunnel(w http.ResponseWriter, r *http.Request) {
	if rt.cloudflareTunnelSecrets == nil {
		writeError(w, http.StatusNotImplemented, "cloudflare tunnel is not configured on this control plane (no master key set)")
		return
	}
	req, ok := decodeJSON[dashboardTunnelRequest](w, r, 1<<12)
	if !ok {
		return
	}
	host, ok := tunnelCheckHostname(req.Hostname)
	if !ok {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "hostname must be a plain domain name such as dash.example.com")
		return
	}
	req.Hostname = host
	req.DryRun = wantsDryRun(r, req.DryRun)
	tc, ok := rt.cloudflareTunnelClient(w, r, true)
	if !ok {
		return
	}
	unlock := lockTunnelWrites()
	defer unlock()
	p, ok := rt.planDashboardTunnel(w, r, tc, req)
	if !ok {
		return
	}
	if req.DryRun {
		unlock()
		writeJSON(w, http.StatusOK, p.resp)
		return
	}
	if dashboardTunnelUnconfirmed(req, p.resp.NeedsConfirm) {
		writeCloudflareError(w, http.StatusConflict, "confirm_required", "this would replace something that exists: "+strings.Join(p.resp.NeedsConfirm, ", "))
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, dashboardTunnelReason) {
		return
	}
	rt.applyDashboardTunnel(w, r, tc, p, unlock)
}

func (rt *Router) applyDashboardTunnel(w http.ResponseWriter, r *http.Request, tc *cloudflarehub.TunnelClient, p dashboardTunnelPlan, unlock func()) {
	ctx := r.Context()
	host := p.resp.Hostname
	if p.tunnel == nil {
		tun, err := tc.Create(ctx, p.resp.TunnelName)
		rt.auditCloudflareTunnel(r, "cloudflare.tunnel.create", tun.ID, p.resp.TunnelName, err)
		if err != nil {
			rt.cloudflareTunnelError(w, "api: dashboard tunnel: create", err)
			return
		}
		p.tunnel, p.resp.TunnelID = &tun, tun.ID
		hubInvTunnels(r, cloudflareHubLayer)
	}
	fail := func(msg string, err error) {
		rt.auditCloudflareTunnel(r, "cloudflare.tunnel.dashboard", p.tunnel.ID, host, err)
		rt.cloudflareTunnelError(w, msg, err)
	}
	if !p.routed {
		route := domainAttachTunnelRoute{TunnelID: p.tunnel.ID, Hostname: host, Service: p.resp.Service}
		if _, ok := rt.attachTunnelRoute(w, r, tc, *p.tunnel, route); !ok {
			return
		}
	}
	if len(p.stale) > 0 || !p.pointed {
		if err := rt.writeDashboardRecord(w, r, p); err != nil {
			if !errors.Is(err, errDashboardAnswered) {
				fail("api: dashboard tunnel: dns record", err)
			}
			return
		}
	}
	if p.start {
		if err := rt.storeLocalConnector(ctx, tc.Token, p.tunnel.ID); err != nil {
			fail("api: dashboard tunnel: start connector", err)
			return
		}
	}
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.dashboard", p.tunnel.ID, host, nil)
	unlock()
	rt.saveDashboardURL(r, &p)
	writeJSON(w, http.StatusOK, p.resp)
}

// saveDashboardURL keeps the old URL unless the check passes; running the request again retries.
func (rt *Router) saveDashboardURL(r *http.Request, p *dashboardTunnelPlan) {
	if rt.ingressSettings == nil {
		return
	}
	p.resp.CheckResult = verifyDashboardHost(r.Context(), p.resp.Hostname)
	if p.resp.CheckResult != tunnelCheckOK {
		return
	}
	u := "https://" + p.resp.Hostname
	err := rt.ingressSettings.SetDashboardURL(r.Context(), u)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.dashboard_url", p.tunnel.ID, u, err)
	if err != nil {
		rt.logger.Error("api: dashboard tunnel: save dashboard url", slog.String("error", err.Error()))
		return
	}
	p.resp.URLSet = true
	rt.statusHost.invalidate()
	rt.nudgeReconciler()
	rt.autoRegisterWebhooks(r.Context())
}

// errDashboardAnswered means the response is already written.
var errDashboardAnswered = errors.New("response already written")

func (rt *Router) writeDashboardRecord(w http.ResponseWriter, r *http.Request, p dashboardTunnelPlan) error {
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureDNS)
	if !ok {
		return errDashboardAnswered
	}
	rec, err := cloudflarehub.NormalizeDNSRecord(p.zone.Name, cloudflarehub.DNSRecord{
		Name: p.resp.Hostname, Type: "CNAME", Content: p.tunnel.ID + tunnelCNAMESuffix, Proxied: true, TTL: 1})
	if err != nil {
		return err
	}
	rec.Comment = cloudflarehub.WithMarker(rec.Comment)
	plan := cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{rec}, Update: []cloudflarehub.DNSChange{}, Delete: p.stale}
	if p.pointed {
		plan.Create = []cloudflarehub.DNSRecord{}
	}
	zref := cloudflarehub.ZoneRef{ID: p.zone.ID, Name: p.zone.Name}
	if errs := rt.applyCloudflareDNSPlan(r, c, zref, plan); len(errs) > 0 {
		return errors.New(errs[0].Error)
	}
	cloudflareHubLayer.invalidateTree(hubAPIBase + "/zones/" + p.zone.ID + "/dns")
	return nil
}
