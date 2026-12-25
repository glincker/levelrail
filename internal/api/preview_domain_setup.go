package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Audit actions for the preview domain.
const (
	auditPreviewDomainEnable  = "preview_domain.enable"
	auditPreviewDomainDisable = "preview_domain.disable"
	previewDomainAuditPath    = "/api/v1/settings/previews/domain"
)

type previewDomainSetupRequest struct {
	Domain  string `json:"domain"`
	Confirm bool   `json:"confirm"`
	Replace bool   `json:"replace"`
}

type previewDomainSetupResponse struct {
	DryRun  bool            `json:"dry_run"`
	Enabled bool            `json:"enabled"`
	Domain  string          `json:"domain"`
	Zone    string          `json:"zone,omitempty"`
	DNS     domainDNSResult `json:"dns"`
}

type previewDomainDisableResponse struct {
	Disabled bool              `json:"disabled"`
	Domain   string            `json:"domain,omitempty"`
	Removed  []domainDNSResult `json:"removed"`
	Leftover []domainDNSResult `json:"leftover,omitempty"`
}

// leftoverDNS picks the results where the record may still exist at the provider.
func leftoverDNS(rs []domainDNSResult) []domainDNSResult {
	var out []domainDNSResult
	for _, r := range rs {
		if r.DNS == dnsResultError || r.DNS == dnsResultSkipped {
			out = append(out, r)
		}
	}
	return out
}

// Stable ids of the status next steps, so a client can turn one into a button.
const (
	pvStepSetup     = "setup"
	pvStepConnect   = "connect_provider"
	pvStepWildcard  = "create_wildcard"
	pvStepPrivate   = "private_target"
	pvStepRetryCert = "retry_certificate"
)

type previewNextStep struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

func (s *previewDomainStatusResponse) addStep(id, action string) {
	s.NextActions = append(s.NextActions, action)
	s.NextSteps = append(s.NextSteps, previewNextStep{ID: id, Action: action})
}

type previewDomainStatusResponse struct {
	Domain         string            `json:"domain"`
	Enabled        bool              `json:"enabled"`
	ZoneFound      bool              `json:"zone_found"`
	Zone           string            `json:"zone,omitempty"`
	Provider       string            `json:"provider,omitempty"`
	WildcardRecord bool              `json:"wildcard_record"`
	RecordValue    string            `json:"record_value,omitempty"`
	Certificate    string            `json:"certificate"`
	PrivateTarget  bool              `json:"private_target"`
	PrivateIPMode  string            `json:"private_ip_mode,omitempty"`
	NextActions    []string          `json:"next_actions"`
	NextSteps      []previewNextStep `json:"next_steps"`
}

// validatePreviewDomain checks syntax, the provider zone and every host the domain must not
// shadow. The apps base domain is allowed: its wildcard record is then reused.
func (rt *Router) validatePreviewDomain(ctx context.Context, domain string) (zone dnsZoneResponse, status int, msg string) {
	if err := validateHostname(domain); err != nil {
		return zone, http.StatusBadRequest, "domain: " + err.Error()
	}
	primary := ""
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil {
		primary = s.PrimaryDomain
	}
	if why := previewDomainStructureError(domain, primary); why != "" {
		return zone, http.StatusBadRequest, why
	}
	if rt.domains != nil {
		owner, err := rt.primaryDomainOwner(ctx, domain)
		if err != nil {
			return zone, http.StatusInternalServerError, "internal error"
		}
		if owner != "" {
			return zone, http.StatusConflict, "the domain already belongs to app " + owner
		}
	}
	zone = rt.zoneLookup(ctx, domain)
	if !zone.Found {
		return zone, http.StatusUnprocessableEntity, "the preview domain must be inside a zone your DNS provider manages: " + zone.Message
	}
	return zone, 0, ""
}

func isPrivateRecordValue(v string) bool {
	ip := net.ParseIP(v)
	return ip != nil && !ingress.IsPubliclyRoutable(ip)
}

// handlePreviewDomainSetup handles POST /api/v1/settings/previews/domain/setup (root). It is a
// dry run unless confirm is set, and a different existing record is replaced only with replace.
func (rt *Router) handlePreviewDomainSetup(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime settings are not available")
		return
	}
	var req previewDomainSetupRequest
	if r.ContentLength != 0 {
		var ok bool
		if req, ok = decodeJSON[previewDomainSetupRequest](w, r, goLiveBodyLimit); !ok {
			return
		}
	}
	ctx := r.Context()
	rt.pdState.setupMu.Lock()
	defer rt.pdState.setupMu.Unlock()
	domain := strings.Trim(strings.ToLower(strings.TrimSpace(req.Domain)), ".")
	zone, status, msg := rt.validatePreviewDomain(ctx, domain)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	// Switching silently would leave the old wildcard record behind for a later holder of the IP.
	if cur := rt.previewDomainRaw(ctx); cur != "" && cur != domain {
		writeError(w, http.StatusConflict, "the preview domain is already "+cur+": disable it first, then set up "+domain)
		return
	}
	wildcard := "*." + domain
	plan, _ := rt.applyDomainDNS(ctx, r, "", wildcard, dnsOpts{Mode: dnsModePreview, Replace: req.Replace, CanWrite: rt.callerIsRoot(r)})
	out := previewDomainSetupResponse{DryRun: !req.Confirm, Domain: domain, Zone: strings.TrimSuffix(zone.Zone, "."), DNS: plan}
	if plan.DNS == dnsResultError || plan.Record == nil {
		out.DryRun = true
		writeJSON(w, http.StatusUnprocessableEntity, out)
		return
	}
	if rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewsDomainPrivateIP) == "block" && isPrivateRecordValue(plan.Record.Value) {
		out.DryRun = true
		writeJSON(w, http.StatusUnprocessableEntity, out)
		return
	}
	if !req.Confirm {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !rt.callerIsRoot(r) {
		writeError(w, http.StatusForbidden, "setting up the preview domain needs the root ability")
		return
	}
	applied, undo := rt.applyDomainDNS(ctx, r, "", wildcard, dnsOpts{Mode: dnsModeAuto, Replace: req.Replace, CanWrite: true})
	out.DNS = applied
	switch applied.DNS {
	case dnsrecords.OutcomeCreated, dnsrecords.OutcomeUpdated, dnsrecords.OutcomeUnchanged:
	case dnsrecords.OutcomeConflict:
		writeJSON(w, http.StatusConflict, out)
		return
	default:
		writeJSON(w, http.StatusBadGateway, out)
		return
	}
	raw, _ := json.Marshal(domain)
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyPreviewsDomain, raw, rt.accessActor(r).name); err != nil {
		rt.logger.Error("api: preview domain: save setting failed", slog.String("error", err.Error()))
		// Put the record back as it was, so a replaced record is not lost.
		for i := len(undo) - 1; i >= 0; i-- {
			if _, uerr := rt.undoOne(ctx, r, "", undo[i]); uerr != nil {
				rt.logger.Warn("api: preview domain: undo after failed save", slog.String("error", uerr.Error()))
			}
		}
		rt.internalError(w, "api: preview domain: save setting after record write", errors.New("the record was written but the setting could not be saved"))
		return
	}
	out.Enabled = true
	rt.nudgeReconciler()
	rt.auditPreviewDomain(r, auditPreviewDomainEnable, domain, http.StatusOK)
	writeJSON(w, http.StatusOK, out)
}

// handlePreviewDomainDisable handles DELETE /api/v1/settings/previews/domain (root). Only the
// wildcard record Levelrail tracked, and only while its value still matches, is removed. A failed removal keeps the setting and returns 502
// unless ?force=true.
func (rt *Router) handlePreviewDomainDisable(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime settings are not available")
		return
	}
	ctx := r.Context()
	rt.pdState.setupMu.Lock()
	defer rt.pdState.setupMu.Unlock()
	domain := rt.previewDomainRaw(ctx)
	out := previewDomainDisableResponse{Domain: domain, Removed: []domainDNSResult{}}
	if domain != "" {
		// The tracked record of the apps base domain is keyed the same, so it is never ours to delete.
		if strings.EqualFold(domain, rt.appsBaseDomain(ctx)) {
			out.Removed = []domainDNSResult{{Domain: "*." + domain, DNS: dnsResultLeftInPlace, Message: "the preview domain is the apps base domain, so its wildcard record belongs to the base domain and was left in place"}}
		} else {
			removed, lerr := rt.removeManagedDNSChecked(ctx, r, "", "*."+domain)
			if removed != nil {
				out.Removed = removed
			}
			// A record that could not be removed keeps the setting, so the next try still knows the domain.
			if left := leftoverDNS(removed); (lerr != nil || len(left) > 0) && r.URL.Query().Get("force") != "true" {
				if lerr != nil {
					rt.logger.Error("api: preview domain: list tracked records failed", slog.String("error", lerr.Error()))
				}
				out.Leftover = left
				writeJSON(w, http.StatusBadGateway, out)
				return
			}
		}
		if _, err := rt.runtimeSettings.Reset(ctx, runtimesettings.KeyPreviewsDomain); err != nil {
			rt.logger.Error("api: preview domain: clear setting failed", slog.String("error", err.Error()))
			rt.internalError(w, "api: preview domain: clear setting", err)
			return
		}
		out.Disabled = true
		rt.auditPreviewDomain(r, auditPreviewDomainDisable, domain, http.StatusOK)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePreviewDomainStatus handles GET /api/v1/settings/previews/domain/status. Read only.
func (rt *Router) handlePreviewDomainStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	domain := rt.previewDomainSetting(ctx)
	out := previewDomainStatusResponse{Domain: domain, Enabled: domain != "", Certificate: "unknown", NextActions: []string{}, NextSteps: []previewNextStep{}}
	if rt.runtimeSettings != nil {
		out.PrivateIPMode = rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewsDomainPrivateIP)
	}
	if domain == "" {
		out.Certificate = "not_applicable"
		out.addStep(pvStepSetup, "enter a preview domain inside a zone your DNS provider manages, then run setup")
		writeJSON(w, http.StatusOK, out)
		return
	}
	zone := rt.previewZoneCached(ctx, domain)
	out.ZoneFound, out.Zone, out.Provider = zone.Found, strings.TrimSuffix(zone.Zone, "."), zone.Provider
	if !zone.Found {
		out.addStep(pvStepConnect, "connect a DNS provider that manages this domain: "+zone.Message)
	} else if rec, ok := rt.previewWildcardCached(ctx, domain, false); ok {
		out.WildcardRecord, out.RecordValue = true, rec
		out.PrivateTarget = isPrivateRecordValue(rec)
	} else {
		out.addStep(pvStepWildcard, "run setup with confirm to create the wildcard record")
	}
	if out.PrivateTarget {
		out.addStep(pvStepPrivate, "the wildcard points at a private address: previews resolve only on networks that can route to it")
	}
	out.Certificate = rt.previewDomainCertState(ctx, domain)
	if out.Certificate == "failing" {
		action := "the wildcard certificate has a problem: check the domain issues and the DNS credential"
		if f, ok := ingress.DefaultACMEFailures().Get("*." + domain); ok {
			action += ". Last CA error: " + f.Error
		}
		out.addStep(pvStepRetryCert, action)
	}
	writeJSON(w, http.StatusOK, out)
}

// previewWildcardRecord reads the zone and returns the value of the wildcard record, if any.
func (rt *Router) previewWildcardRecord(ctx context.Context, domain string) (string, bool) {
	v, found, err := rt.previewWildcardLookup(ctx, domain)
	return v, found && err == nil
}

// PreviewWildcardState is what ingress needs for the wildcard certificate: the preview domain, whether
// its wildcard record is confirmed (the same check previewDNS uses) and hosts that keep their own certificates.
func (rt *Router) PreviewWildcardState(ctx context.Context) (domain string, confirmed bool, keep, hosts []string) {
	domain = rt.previewDomainSetting(ctx)
	if domain == "" {
		return "", false, nil, nil
	}
	confirmed = rt.previewWildcardForIngress(domain)
	pol := rt.previewNamePolicy(ctx)
	labels := append([]string{pol.DashboardLabel}, pol.Reserved...)
	for _, l := range labels {
		if l != "" {
			keep = append(keep, l+"."+domain)
		}
	}
	return domain, confirmed, keep, rt.previewDeployHosts(ctx, domain)
}

// previewDeployHosts lists the hosts of real preview and branch deploys one label under domain.
func (rt *Router) previewDeployHosts(ctx context.Context, domain string) []string {
	var out []string
	add := func(host string) {
		if h := strings.ToLower(host); oneLabelUnder(h, domain) {
			out = append(out, h)
		}
	}
	if rt.previewEnvironments != nil {
		if all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx); err == nil {
			for _, p := range all {
				add(p.Domain)
			}
		}
	}
	if rt.branchDeploys != nil {
		if all, err := rt.branchDeploys.ListBranchDeploys(ctx); err == nil {
			for _, b := range all {
				add(b.Domain)
			}
		}
	}
	return out
}

// previewDomainCertState is "failing" on a recorded CA error or ingress issue for the wildcard
// host, "ok" when there is neither, and "unknown" when no pass result is available.
func (rt *Router) previewDomainCertState(ctx context.Context, domain string) string {
	if _, failed := ingress.DefaultACMEFailures().Get("*." + domain); failed {
		return "failing"
	}
	reader, ok := rt.domainTLSCert.(domainConditionsReader)
	if !ok {
		return "unknown"
	}
	conds, _, known, err := reader.ListDomainConditions(ctx)
	if err != nil || !known {
		return "unknown"
	}
	for _, c := range conds {
		if strings.EqualFold(c.Domain, "*."+domain) || strings.EqualFold(c.Domain, domain) {
			return "failing"
		}
	}
	return "ok"
}

// auditPreviewDomain writes a named audit row for a preview domain change.
func (rt *Router) auditPreviewDomain(r *http.Request, action, domain string, status int) {
	rt.auditNamedChange(r, action, previewDomainAuditPath+"#"+domain, status)
}

// auditNamedChange writes a root audit row under a named action.
func (rt *Router) auditNamedChange(r *http.Request, action, path string, status int) {
	rt.auditNamedDetail(r, action, path, status, "")
}

// auditNamedDetail is auditNamedChange with a detail. It also records a change whose client has gone.
func (rt *Router) auditNamedDetail(r *http.Request, action, path string, status int, detail string) {
	if rt.auditLog == nil {
		return
	}
	r = r.WithContext(context.WithoutCancel(r.Context()))
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: audit save failed", slog.String("error", err.Error()))
	}
}
