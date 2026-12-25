package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/setupguide"
	"github.com/glincker/levelrail/internal/store"
)

const (
	accessModeIP     = "ip"
	accessModeDomain = "domain"
	accessModeTunnel = "tunnel"

	accessSourceChosen   = "chosen"
	accessSourceDetected = "detected"

	accessOptionReady      = "ready"
	accessOptionIncomplete = "incomplete"
	accessOptionNotSetUp   = "not_set_up"

	accessCheckOK      = "ok"
	accessCheckMissing = "missing"
	accessCheckWarn    = "warn"

	accessModeKey      = "access_mode"
	accessDomainKey    = "access_domain"
	accessDismissedKey = "access_dismissed"

	accessFixID           = "settings.domains.detected"
	accessSuggestionParam = "suggestion_id"
)

type accessRequestKey struct{}

type accessRequest struct {
	host      string
	viaTunnel bool
	httpsOK   bool
}

type accessCheck struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Action string `json:"action,omitempty"`
}

type accessOption struct {
	Mode       string                `json:"mode"`
	State      string                `json:"state"`
	Checks     []accessCheck         `json:"checks"`
	DNSRecords []dnsRecordSuggestion `json:"dns_records"`
}

type accessCurrent struct {
	DashboardURL   string `json:"dashboard_url"`
	PrimaryDomain  string `json:"primary_domain"`
	AppsBaseDomain string `json:"apps_base_domain"`
}

type accessSetupResource struct {
	Mode       string            `json:"mode"`
	ModeSource string            `json:"mode_source"`
	Domain     string            `json:"domain"`
	Options    []accessOption    `json:"options"`
	Current    accessCurrent     `json:"current"`
	Suggestion *accessSuggestion `json:"suggestion"`
}

type accessSetupUpdate struct {
	Mode              *string `json:"mode"`
	Domain            *string `json:"domain"`
	DismissSuggestion *bool   `json:"dismiss_suggestion"`
}

type accessApplyRequest struct {
	Confirm        bool    `json:"confirm"`
	DashboardURL   *string `json:"dashboard_url"`
	PrimaryDomain  *string `json:"primary_domain"`
	AppsBaseDomain *string `json:"apps_base_domain"`
	// SuggestionID names the reviewed suggestion; required when no field is given.
	SuggestionID string `json:"suggestion_id"`
}

// accessError carries the HTTP status a refused apply maps to.
type accessError struct {
	status int
	msg    string
	zones  []string
}

func (e *accessError) Error() string { return e.msg }

// withAccessRequest records where a root caller reached the dashboard; anyone else's Host header is ignored.
func (rt *Router) withAccessRequest(ctx context.Context, r *http.Request) context.Context {
	// ref: fc61a46e20bc
	if !rt.callerHasAbility(r, AbilityRoot) {
		return ctx
	}
	return context.WithValue(ctx, accessRequestKey{}, accessRequest{
		host:      comparableHost(r.Host),
		viaTunnel: ingressHopOf(r).tunnel,
		httpsOK:   requestIsHTTPS(r) || peerIsLoopback(r) || rt.allowInsecureLogin,
	})
}

func (rt *Router) accessSetting(ctx context.Context, key string) string {
	if rt.fixit.store == nil {
		return ""
	}
	v, _, err := rt.fixit.store.GetFixitSetting(ctx, key)
	if err != nil {
		rt.logger.Warn("api: access setup: read setting", slog.String("key", key), slog.String("error", err.Error()))
		return ""
	}
	return v
}

func (rt *Router) setAccessSetting(ctx context.Context, key, value, actor string) error {
	if rt.fixit.store == nil {
		return &accessError{status: http.StatusNotImplemented, msg: "access setup is not available on this control plane"}
	}
	if err := rt.fixit.store.SetFixitSetting(ctx, key, value, actor, time.Now()); err != nil {
		return fmt.Errorf("save %s: %w", key, err)
	}
	return nil
}

func (rt *Router) tunnelEnabled(ctx context.Context) bool {
	if rt.cloudflareTunnel == nil {
		return false
	}
	s, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(ctx)
	return err == nil && s.Enabled
}

// tunnelHostnames is root only: the routes come from the connector log, which only root may read.
func (rt *Router) tunnelHostnames(ctx context.Context) []string {
	if _, root := ctx.Value(accessRequestKey{}).(accessRequest); !root {
		return nil
	}
	if rt.cloudflareTunnel == nil || rt.execRuntime == nil {
		return nil
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		rt.logger.Debug("api: access setup: tunnel runtime", slog.String("error", err.Error()))
		return nil
	}
	return rt.tunnelRoutes.Hostnames(ctx, rt.cloudflareTunnel, runtime, rt.brand.ShortName)
}

// requestHostServed reports whether the host the caller used really leads to this server.
func (rt *Router) requestHostServed(ctx context.Context, f accessFacts) bool {
	if f.viaTunnel || slices.Contains(f.tunnelHosts, f.requestHost) {
		return true
	}
	expected := ""
	if ips := rt.detectedPublicIPs(ctx); len(ips) > 0 {
		expected = ips[0]
	}
	status := rt.runDomainCheck(ctx, f.requestHost, expected).Status
	return status == domainCheckStatusConnected || status == domainCheckStatusPropagating
}

func (rt *Router) accessFacts(ctx context.Context) (accessFacts, error) {
	f := accessFacts{claimed: map[string]bool{}, internalSuffixes: rt.internalSuffixes(ctx)}
	req, _ := ctx.Value(accessRequestKey{}).(accessRequest)
	f.requestHost, f.viaTunnel, f.httpsOK = req.host, req.viaTunnel, req.httpsOK

	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return f, fmt.Errorf("read ingress settings: %w", err)
	}
	f.primary, f.appsBase = settings.PrimaryDomain, settings.AppsBaseDomain
	if f.dashboardURL, err = rt.effectiveDashboardURL(ctx); err != nil {
		return f, fmt.Errorf("read dashboard url: %w", err)
	}
	if f.appDomains, err = rt.domains.ListServiceDomains(ctx); err != nil {
		return f, fmt.Errorf("list app domains: %w", err)
	}
	claims, err := rt.routeClaims(ctx)
	if err != nil {
		return f, err
	}
	for _, c := range claims {
		f.claimed[c.domain] = true
	}
	f.tunnelHosts = rt.tunnelHostnames(ctx)
	if publicName(f.requestHost, f.internalSuffixes...) {
		f.requestHostServed = rt.requestHostServed(ctx, f)
	}
	for _, h := range append([]string{f.requestHost}, f.tunnelHosts...) {
		taken, err := rt.isStatusPageHost(ctx, h)
		if err != nil {
			return f, fmt.Errorf("check status page host: %w", err)
		}
		if taken {
			f.claimed[h] = true
		}
	}
	return f, nil
}

func (rt *Router) accessSuggestionFor(ctx context.Context) (accessFacts, accessSuggestion, error) {
	f, err := rt.accessFacts(ctx)
	if err != nil {
		return f, accessSuggestion{}, err
	}
	s := suggestAccess(f)
	s.Dismissed = s.ID != "" && rt.accessSetting(ctx, accessDismissedKey) == s.ID
	return f, s, nil
}

func (rt *Router) accessSetupView(ctx context.Context) (accessSetupResource, error) {
	f, s, err := rt.accessSuggestionFor(ctx)
	if err != nil {
		return accessSetupResource{}, err
	}
	res := accessSetupResource{
		Mode: rt.accessSetting(ctx, accessModeKey), ModeSource: accessSourceChosen,
		Domain:  rt.accessSetting(ctx, accessDomainKey),
		Current: accessCurrent{DashboardURL: f.dashboardURL, PrimaryDomain: f.primary, AppsBaseDomain: f.appsBase},
	}
	if res.Mode == "" {
		res.ModeSource = accessSourceDetected
		switch {
		case rt.tunnelEnabled(ctx):
			res.Mode = accessModeTunnel
		case publicName(f.primary, f.internalSuffixes...):
			res.Mode = accessModeDomain
		default:
			res.Mode = accessModeIP
		}
	}
	res.Options = []accessOption{
		rt.accessIPOption(ctx),
		rt.accessDomainOption(ctx, f, res.Domain),
		rt.accessTunnelOption(ctx, f),
	}
	if len(s.Changes) > 0 || len(s.Notes) > 0 {
		res.Suggestion = &s
	}
	return res, nil
}

func newAccessOption(mode string, configured bool, checks []accessCheck, records []dnsRecordSuggestion) accessOption {
	o := accessOption{Mode: mode, State: accessOptionReady, Checks: checks, DNSRecords: records}
	if o.DNSRecords == nil {
		o.DNSRecords = []dnsRecordSuggestion{}
	}
	for _, c := range checks {
		if c.State == accessCheckMissing {
			o.State = accessOptionIncomplete
		}
	}
	if !configured {
		o.State = accessOptionNotSetUp
	}
	return o
}

func accessPass(id, label, detail string) accessCheck {
	return accessCheck{ID: id, State: accessCheckOK, Label: label, Detail: detail}
}

func accessTodo(id, label, detail, action string) accessCheck {
	return accessCheck{ID: id, State: accessCheckMissing, Label: label, Detail: detail, Action: action}
}

func (rt *Router) accessIPOption(ctx context.Context) accessOption {
	var checks []accessCheck
	ips := rt.detectedPublicIPs(ctx)
	if len(ips) > 0 {
		checks = append(checks, accessPass("public_ip", "Public address", strings.Join(ips, ", ")))
	} else {
		checks = append(checks, accessTodo("public_ip", "Public address", "no public IP address was detected", "Set the server address under Settings, General."))
	}
	checks = append(checks, accessCheck{
		ID: "encryption", State: accessCheckWarn, Label: "Encrypted sign-in",
		Detail: "an IP address cannot get a public certificate, so the dashboard is not trusted by browsers",
		Action: "Use your own domain or a tunnel for trusted https.",
	})
	return newAccessOption(accessModeIP, true, checks, nil)
}

func addressRecords(name string, ips []string) []dnsRecordSuggestion {
	var out []dnsRecordSuggestion
	for _, ip := range ips {
		parsed := net.ParseIP(ip)
		if parsed == nil {
			continue
		}
		typ := "A"
		if parsed.To4() == nil {
			typ = "AAAA"
		}
		out = append(out, dnsRecordSuggestion{Type: typ, Name: name, Value: ip})
	}
	return out
}

func (rt *Router) accessDomainOption(ctx context.Context, f accessFacts, chosen string) accessOption {
	domain := chosen
	if domain == "" && publicName(f.primary, f.internalSuffixes...) {
		domain = f.primary
	}
	if domain == "" {
		return newAccessOption(accessModeDomain, false, []accessCheck{
			accessTodo("domain", "Domain", "no domain is chosen", "Enter the domain this server should answer on."),
		}, nil)
	}
	checks := []accessCheck{accessPass("domain", "Domain", domain)}
	ips := rt.detectedPublicIPs(ctx)
	base := f.appsBase
	if base == "" {
		base = domain
	}
	records := append(addressRecords(domain, ips), addressRecords("*."+base, ips)...)

	expected := ""
	if len(ips) > 0 {
		expected = ips[0]
	}
	switch rt.runDomainCheck(ctx, domain, expected).Status {
	case domainCheckStatusConnected, domainCheckStatusPropagating:
		checks = append(checks, accessPass("dns", "DNS records", domain+" points at this server"))
	default:
		checks = append(checks, accessTodo("dns", "DNS records", domain+" does not point at this server yet", "Create the DNS records listed here, then check again."))
	}
	if strings.EqualFold(f.primary, domain) {
		checks = append(checks, accessPass("primary_domain", "Primary domain", domain))
	} else {
		checks = append(checks, accessTodo("primary_domain", "Primary domain", "not set to "+domain, "Apply the primary domain."))
	}
	checks = append(checks, accessDashboardCheck(f.dashboardURL, domain, f.internalSuffixes...))
	return newAccessOption(accessModeDomain, true, checks, records)
}

func accessDashboardCheck(dashboardURL, host string, internal ...string) accessCheck {
	h := urlHost(dashboardURL)
	if strings.HasPrefix(dashboardURL, "https://") && publicName(h, internal...) && (host == "" || h == comparableHost(host)) {
		return accessPass("dashboard_url", "Dashboard URL", dashboardURL)
	}
	detail := "not set"
	if dashboardURL != "" {
		detail = dashboardURL
	}
	return accessTodo("dashboard_url", "Dashboard URL", detail, "Open the dashboard over https at the new address and apply the dashboard URL.")
}

func (rt *Router) accessTunnelOption(ctx context.Context, f accessFacts) accessOption {
	if !rt.tunnelEnabled(ctx) {
		return newAccessOption(accessModeTunnel, false, []accessCheck{
			accessTodo("tunnel_enabled", "Cloudflare tunnel", "not configured", "Add the connector token under Settings, Cloudflare tunnel (CLI: cloudflare-tunnel set)."),
		}, nil)
	}
	checks := []accessCheck{accessPass("tunnel_enabled", "Cloudflare tunnel", "configured")}
	connected := false
	if conditions, err := rt.deploys.GetConditions(ctx, cloudflaretunnel.ControllerName); err == nil {
		for _, c := range conditions {
			connected = connected || (c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue)
		}
	}
	if connected {
		checks = append(checks, accessPass("connector", "Connector", "running"))
	} else {
		checks = append(checks, accessTodo("connector", "Connector", "the connector is not ready", "Read the connector log (CLI: cloudflare-tunnel logs)."))
	}
	_, root := ctx.Value(accessRequestKey{}).(accessRequest)
	switch {
	case !root:
	case len(f.tunnelHosts) > 0:
		checks = append(checks, accessPass("public_hostname", "Public hostname", strings.Join(f.tunnelHosts, ", ")))
	default:
		checks = append(checks, accessCheck{
			ID: "public_hostname", State: accessCheckWarn, Label: "Public hostname",
			Detail: "no public hostname seen in the connector log yet",
			Action: "In Cloudflare, add a public hostname for this tunnel that points at host.docker.internal.",
		})
	}
	host := ""
	if h := urlHost(f.dashboardURL); !slices.Contains(f.tunnelHosts, h) && len(f.tunnelHosts) > 0 && !publicName(h, f.internalSuffixes...) {
		host = f.tunnelHosts[0]
	}
	checks = append(checks, accessDashboardCheck(f.dashboardURL, host, f.internalSuffixes...))
	return newAccessOption(accessModeTunnel, true, checks, nil)
}

// applyAccess saves the given domain fields; nil leaves a field alone and nothing else changes.
func (rt *Router) applyAccess(ctx context.Context, dashboardURL, primary, appsBase *string, actor string) error {
	req, _ := ctx.Value(accessRequestKey{}).(accessRequest)
	prev, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return fmt.Errorf("read ingress settings: %w", err)
	}
	next := prev
	lower := func(p *string) string { return strings.ToLower(strings.TrimSpace(*p)) }
	bad := func(msg string) error { return &accessError{status: http.StatusBadRequest, msg: msg} }
	conflict := func(msg string) error { return &accessError{status: http.StatusConflict, msg: msg} }

	var dash string
	if dashboardURL != nil {
		if dash, err = normalizeDashboardURL(*dashboardURL); err != nil {
			return bad(err.Error())
		}
		if strings.HasPrefix(dash, "https://") && !req.httpsOK {
			return conflict("open the dashboard at " + dash + " and apply from there, so sign-in over https is proven to work first")
		}
		// Applying already asks for a yes, so only an address that must not be saved stops it.
		doubt, err := rt.doubtDashboardURL(ctx, dash, req.host != "" && req.host == urlHost(dash))
		if err != nil {
			return err
		}
		if doubt != nil && !doubt.confirmable {
			return conflict(doubt.reason)
		}
		warning, err := rt.passkeyURLWarning(ctx, dash)
		if err != nil {
			return err
		}
		if warning != "" {
			return conflict(warning + ". Change the dashboard URL under Settings, Addresses to confirm")
		}
	}
	if primary != nil {
		next.PrimaryDomain = lower(primary)
		if next.PrimaryDomain != "" {
			if err := validateHostname(next.PrimaryDomain); err != nil {
				return bad("primary_domain: " + err.Error())
			}
		}
	}
	primaryChanged := !strings.EqualFold(next.PrimaryDomain, prev.PrimaryDomain)
	if primaryChanged {
		if req.host != "" && req.host == comparableHost(prev.PrimaryDomain) {
			return conflict("you are signed in at the current primary domain, which this would stop serving; open the dashboard at the new address first")
		}
		if next.PrimaryDomain != "" {
			owner, err := rt.primaryDomainOwner(ctx, next.PrimaryDomain)
			if err != nil {
				return fmt.Errorf("check primary domain: %w", err)
			}
			if owner != "" {
				return conflict(standaloneConflictMessage(next.PrimaryDomain, owner))
			}
		}
	}
	if appsBase != nil {
		next.AppsBaseDomain = lower(appsBase)
		// A manual wildcard record is valid, so a zone is required only when a DNS provider is connected.
		if base := next.AppsBaseDomain; base != "" && base != prev.AppsBaseDomain {
			if err := validateHostname(base); err != nil {
				return bad("apps_base_domain: " + err.Error())
			}
			if z := rt.zoneLookup(ctx, "app."+base); z.Configured && !z.Found && !rt.lanDNSCovers(ctx, base) {
				return &accessError{status: http.StatusBadRequest, msg: "apps_base_domain must be inside a zone your DNS provider manages: " + z.Message, zones: z.Zones}
			}
			taken, err := rt.isStatusPageHost(ctx, base)
			if err != nil {
				return fmt.Errorf("check status page host: %w", err)
			}
			if taken {
				return conflict(standaloneConflictMessage(base, statusPageHostLabel))
			}
		}
	}
	if err := validateIngressSettingsRequest(ingressSettingsResource{PrimaryDomain: next.PrimaryDomain, ACMEEnabled: next.ACMEEnabled, ACMEEmail: next.ACMEEmail}); err != nil {
		return bad(err.Error())
	}

	if primary != nil {
		// Written first so the reconciler never asks a public CA for a host the tunnel terminates.
		upstream := ""
		h := next.PrimaryDomain
		if h != "" && ((req.viaTunnel && h == req.host) || slices.Contains(rt.tunnelHostnames(ctx), h)) {
			upstream = h
		}
		if primaryChanged || upstream != "" {
			if err := rt.setAccessSetting(ctx, store.UpstreamTLSHostSettingKey, upstream, actor); err != nil {
				return err
			}
		}
	}
	if next != prev {
		rt.purgeOnIssuerChange(ctx, prev, next)
		if err := rt.ingressSettings.UpdateIngressSettings(ctx, next); err != nil {
			return fmt.Errorf("save ingress settings: %w", err)
		}
	}
	if dashboardURL != nil {
		if err := rt.ingressSettings.SetDashboardURL(ctx, dash); err != nil {
			return fmt.Errorf("save dashboard url: %w", err)
		}
	}
	rt.statusHost.invalidate()
	rt.nudgeReconciler()
	if primary != nil || dashboardURL != nil {
		rt.autoRegisterWebhooks(ctx)
	}
	return nil
}

func (rt *Router) applyAccessSuggestion(ctx context.Context, s accessSuggestion, actor string) error {
	var dash, primary, base *string
	for _, c := range s.Changes {
		to := c.To
		switch c.Field {
		case accessFieldDashboardURL:
			dash = &to
		case accessFieldPrimary:
			primary = &to
		case accessFieldAppsBase:
			base = &to
		}
	}
	return rt.applyAccess(ctx, dash, primary, base, actor)
}

// matchAccessSuggestion refuses to apply a suggestion other than the one the caller reviewed.
func matchAccessSuggestion(s accessSuggestion, id string) error {
	switch id {
	case s.ID:
		return nil
	case "":
		return &accessError{status: http.StatusBadRequest, msg: "suggestion_id is required to apply the detected defaults"}
	}
	return &accessError{status: http.StatusConflict, msg: "the detected defaults changed, review them again before applying"}
}

func (rt *Router) writeAccessError(w http.ResponseWriter, context string, err error) {
	var ae *accessError
	if !errors.As(err, &ae) {
		rt.internalError(w, context, err)
		return
	}
	if len(ae.zones) > 0 {
		writeZoneError(w, ae.msg, ae.zones)
		return
	}
	writeError(w, ae.status, ae.msg)
}

// handleGetAccessSetup returns how the server is reached, what is missing and the suggested domain settings.
func (rt *Router) handleGetAccessSetup(w http.ResponseWriter, r *http.Request) {
	view, err := rt.accessSetupView(rt.withAccessRequest(r.Context(), r))
	if err != nil {
		rt.internalError(w, "api: get access setup", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleUpdateAccessSetup records the chosen way to reach the server or dismisses the suggestion.
func (rt *Router) handleUpdateAccessSetup(w http.ResponseWriter, r *http.Request) {
	var req accessSetupUpdate
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ctx := rt.withAccessRequest(r.Context(), r)
	actor := rt.setupGuideActor(r)
	values := map[string]string{}
	if req.Mode != nil {
		switch *req.Mode {
		case "", accessModeIP, accessModeDomain, accessModeTunnel:
			values[accessModeKey] = *req.Mode
		default:
			writeError(w, http.StatusBadRequest, `mode must be "ip", "domain" or "tunnel"`)
			return
		}
	}
	if req.Domain != nil {
		d := strings.ToLower(strings.TrimSpace(*req.Domain))
		if msg := rt.accessDomainProblem(r.Context(), d); d != "" && msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		values[accessDomainKey] = d
	}
	if req.DismissSuggestion != nil {
		values[accessDismissedKey] = ""
		if *req.DismissSuggestion {
			_, s, err := rt.accessSuggestionFor(ctx)
			if err != nil {
				rt.internalError(w, "api: access setup: suggestion", err)
				return
			}
			values[accessDismissedKey] = s.ID
		}
	}
	for key, v := range values {
		if err := rt.setAccessSetting(ctx, key, v, actor); err != nil {
			rt.writeAccessError(w, "api: update access setup", err)
			return
		}
	}
	rt.handleGetAccessSetup(w, r)
}

// handleApplyAccessSetup saves the suggested or given domain settings after an explicit confirm.
func (rt *Router) handleApplyAccessSetup(w http.ResponseWriter, r *http.Request) {
	var req accessApplyRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm must be true to apply domain settings")
		return
	}
	ctx := rt.withAccessRequest(r.Context(), r)
	actor := rt.setupGuideActor(r)
	var err error
	if req.DashboardURL == nil && req.PrimaryDomain == nil && req.AppsBaseDomain == nil {
		var s accessSuggestion
		if _, s, err = rt.accessSuggestionFor(ctx); err == nil {
			if len(s.Changes) == 0 {
				writeError(w, http.StatusConflict, "there is nothing to apply")
				return
			}
			if err = matchAccessSuggestion(s, req.SuggestionID); err == nil {
				err = rt.applyAccessSuggestion(ctx, s, actor)
			}
		}
	} else {
		err = rt.applyAccess(ctx, req.DashboardURL, req.PrimaryDomain, req.AppsBaseDomain, actor)
	}
	if err != nil {
		rt.writeAccessError(w, "api: apply access setup", err)
		return
	}
	rt.handleGetAccessSetup(w, r)
}

func (rt *Router) collectSetupGuideAccess(ctx context.Context, in *setupguide.Input) {
	in.AccessMode = rt.accessSetting(ctx, accessModeKey)
	realHTTPS := strings.HasPrefix(in.DashboardURL, "https://") && publicName(urlHost(in.DashboardURL), rt.internalSuffixes(ctx)...)
	switch in.AccessMode {
	case accessModeIP:
		in.AccessReady = true
	case accessModeDomain:
		if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil {
			in.AccessReady = s.PrimaryDomain != "" && rt.accessDomainProblem(ctx, strings.ToLower(s.PrimaryDomain)) == ""
		}
	case accessModeTunnel:
		in.AccessReady = rt.tunnelEnabled(ctx) && realHTTPS
	default:
		in.AccessReady = realHTTPS
	}
}

func (rt *Router) domainDefaultsFix() fixit.Fix {
	return fixit.Fix{
		ID: accessFixID, CheckID: "domain_defaults", Subject: SubjectSettings, Kind: fixit.KindAuto,
		Title:      "Use the domain you already reach this server on",
		Why:        "The dashboard address or the domain for new apps still points at an IP style hostname.",
		Risk:       fixit.RiskExposes,
		Reversible: true,
		Detect: func(ctx context.Context) (fixit.Applicability, error) {
			_, s, err := rt.accessSuggestionFor(ctx)
			if err != nil {
				return fixit.Applicability{}, err
			}
			a := fixit.Applicability{Failing: len(s.Changes) > 0 && !s.Dismissed, Signature: s.ID, Detail: "domain defaults look right"}
			if a.Failing {
				a.Param = &fixit.Param{Name: accessSuggestionParam, Default: s.ID, Options: []fixit.Option{{Value: s.ID, Label: "the changes listed"}}}
				a.Detail = "better domain defaults were detected"
				for _, c := range s.Changes {
					a.Changes = append(a.Changes, fixit.Change{Label: c.Field, Detail: c.To + ": " + c.Why})
				}
			}
			return a, nil
		},
		Run: func(ctx context.Context, in fixit.Input) error {
			_, s, err := rt.accessSuggestionFor(ctx)
			if err != nil {
				return err
			}
			if err := matchAccessSuggestion(s, in.Params[accessSuggestionParam]); err != nil {
				return err
			}
			return rt.applyAccessSuggestion(ctx, s, in.Actor)
		},
	}
}
