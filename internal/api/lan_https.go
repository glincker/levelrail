package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Audit actions for the LAN domain.
const (
	auditLANDomainEnable  = "lan_domain.enable"
	auditLANDomainDisable = "lan_domain.disable"
	lanDomainAuditPath    = "/api/v1/settings/ingress/lan"

	msgLANDomainManaged = "set the LAN domain with POST /api/v1/settings/ingress/lan/setup and turn it off with DELETE /api/v1/settings/ingress/lan"
)

// lanSetupKey marks the one write path that validates and audits the LAN domain.
type lanSetupKey struct{}

// lanDomainGuard refuses to change the LAN domain outside its setup route.
func (rt *Router) lanDomainGuard(ctx context.Context, canonical string) error {
	if ctx.Value(lanSetupKey{}) != nil || canonical == rt.lanDomain(ctx) {
		return nil
	}
	return &runtimesettings.ValidationError{Key: runtimesettings.KeyIngressLANDomain, Message: msgLANDomainManaged}
}

// lanShadowError refuses a LAN domain whose private records would override public names.
func (rt *Router) lanShadowError(ctx context.Context, domain, zone string) (status int, msg string) {
	if strings.EqualFold(domain, strings.TrimSuffix(zone, ".")) {
		return http.StatusBadRequest, "the LAN domain must be a subdomain such as home." + domain + ", not the whole zone"
	}
	pd := rt.previewDomainRaw(ctx)
	if strings.EqualFold(pd, domain) {
		return http.StatusConflict, domain + " is the preview domain, which needs its own subdomain"
	}
	// Once enabled, names below the LAN domain are expected to resolve privately.
	if strings.EqualFold(rt.lanDomain(ctx), domain) {
		return 0, ""
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		rt.logger.Error("api: lan domain: load ingress settings failed", slog.String("error", err.Error()))
		return http.StatusInternalServerError, "internal error"
	}
	apps, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		rt.logger.Error("api: lan domain: list app domains failed", slog.String("error", err.Error()))
		return http.StatusInternalServerError, "internal error"
	}
	taken := []string{settings.PrimaryDomain, pd}
	for _, a := range apps {
		taken = append(taken, a.Domain)
	}
	for _, name := range taken {
		if name != "" && ingress.UnderLANDomain(strings.TrimPrefix(name, "*."), domain) {
			return http.StatusConflict, domain + " would send the public name " + name + " to a private address, choose a subdomain that nothing uses"
		}
	}
	return 0, ""
}

type lanDomainSetupRequest struct {
	Domain  string `json:"domain"`
	Address string `json:"address,omitempty"`
	Confirm bool   `json:"confirm"`
	Replace bool   `json:"replace"`
}

type lanDomainSetupResponse struct {
	DryRun  bool            `json:"dry_run"`
	Enabled bool            `json:"enabled"`
	Domain  string          `json:"domain"`
	Address string          `json:"address"`
	DNS     domainDNSResult `json:"dns"`
}

type lanDomainStatusResponse struct {
	Domain         string   `json:"domain"`
	Enabled        bool     `json:"enabled"`
	Address        string   `json:"address,omitempty"`
	AddressAuto    bool     `json:"address_auto"`
	Provider       string   `json:"provider,omitempty"`
	Zone           string   `json:"zone,omitempty"`
	WildcardRecord bool     `json:"wildcard_record"`
	RecordValue    string   `json:"record_value,omitempty"`
	Certificate    string   `json:"certificate"`
	NextActions    []string `json:"next_actions"`
}

type lanDomainDisableResponse struct {
	Disabled bool              `json:"disabled"`
	Domain   string            `json:"domain,omitempty"`
	Removed  []domainDNSResult `json:"removed"`
	Leftover []domainDNSResult `json:"leftover,omitempty"`
}

func (rt *Router) lanDomain(ctx context.Context) string {
	// ref: 0385d2109ce8
	if rt.runtimeSettings == nil {
		return ""
	}
	return rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressLANDomain)
}

// lanAddress is the saved address, else the detected private one. auto reports detection.
func (rt *Router) lanAddress(ctx context.Context) (ip string, auto bool) {
	if v := rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressLANAddress); v != "" {
		return v, false
	}
	ip, _ = privateLANNetwork()
	return ip, true
}

// lanAddressFor is the private address domain must resolve to, or "" outside the LAN domain.
func (rt *Router) lanAddressFor(ctx context.Context, domain string) (string, error) {
	if !ingress.UnderLANDomain(domain, rt.lanDomain(ctx)) {
		return "", nil
	}
	ip, _ := rt.lanAddress(ctx)
	if !runtimesettings.IsLANAddress(ip) {
		return "", errors.New("the LAN address could not be detected, set " + runtimesettings.KeyIngressLANAddress)
	}
	return ip, nil
}

// handleSetupLANDomain previews or applies the LAN domain and its wildcard record. It writes
// only with confirm, and replaces a different existing record only with replace.
func (rt *Router) handleSetupLANDomain(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime settings are not available")
		return
	}
	req, ok := decodeJSON[lanDomainSetupRequest](w, r, goLiveBodyLimit)
	if !ok {
		return
	}
	ctx := r.Context()
	rt.pdState.setupMu.Lock()
	defer rt.pdState.setupMu.Unlock()

	domain := strings.Trim(strings.ToLower(strings.TrimSpace(req.Domain)), ".")
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	if err := validateHostname(domain); err != nil {
		writeError(w, http.StatusBadRequest, "domain: "+err.Error())
		return
	}
	if cur := rt.lanDomain(ctx); cur != "" && cur != domain {
		writeError(w, http.StatusConflict, "the LAN domain is already "+cur+": disable it first, then set up "+domain)
		return
	}
	address := strings.TrimSpace(req.Address)
	if address == "" {
		address, _ = rt.lanAddress(ctx)
	}
	if !runtimesettings.IsLANAddress(address) {
		writeError(w, http.StatusUnprocessableEntity, "give a private IPv4 address for this server, none was given or detected")
		return
	}
	zone := rt.zoneLookup(ctx, domain)
	if !zone.Found {
		writeError(w, http.StatusUnprocessableEntity, "the LAN domain must be inside a zone your DNS provider manages: "+zone.Message)
		return
	}
	if status, msg := rt.lanShadowError(ctx, domain, zone.Zone); status != 0 {
		writeError(w, status, msg)
		return
	}

	wildcard := "*." + domain
	plan, _ := rt.applyDomainDNS(ctx, r, "", wildcard, dnsOpts{Mode: dnsModePreview, Replace: req.Replace, CanWrite: true, LANAddress: address})
	out := lanDomainSetupResponse{DryRun: true, Domain: domain, Address: address, DNS: plan}
	if plan.DNS == dnsResultError || plan.Record == nil {
		writeJSON(w, http.StatusUnprocessableEntity, out)
		return
	}
	if !req.Confirm {
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.DryRun = false
	applied, undo := rt.applyDomainDNS(ctx, r, "", wildcard, dnsOpts{Mode: dnsModeAuto, Replace: req.Replace, CanWrite: true, LANAddress: address})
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
	// An address that was only detected stays unsaved, so a later address change is picked up.
	save := map[string]string{runtimesettings.KeyIngressLANDomain: domain}
	if a := strings.TrimSpace(req.Address); a != "" {
		save[runtimesettings.KeyIngressLANAddress] = a
	}
	for key, value := range save {
		raw, _ := json.Marshal(value)
		if _, err := rt.runtimeSettings.Set(context.WithValue(ctx, lanSetupKey{}, true), key, raw, rt.accessActor(r).name); err != nil {
			for i := len(undo) - 1; i >= 0; i-- {
				if _, uerr := rt.undoOne(ctx, r, "", undo[i]); uerr != nil {
					rt.logger.Warn("api: lan domain: undo after failed save", slog.String("error", uerr.Error()))
				}
			}
			rt.internalError(w, "api: lan domain: save setting after record write", err)
			return
		}
	}
	out.Enabled = true
	rt.nudgeReconciler()
	rt.auditNamedChange(r, auditLANDomainEnable, lanDomainAuditPath+"#"+domain, http.StatusOK)
	writeJSON(w, http.StatusOK, out)
}

// handleDisableLANDomain turns the LAN domain off and removes only the wildcard record
// Levelrail created. A failed removal keeps the setting unless ?force=true.
func (rt *Router) handleDisableLANDomain(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime settings are not available")
		return
	}
	ctx := r.Context()
	rt.pdState.setupMu.Lock()
	defer rt.pdState.setupMu.Unlock()

	domain := rt.lanDomain(ctx)
	out := lanDomainDisableResponse{Domain: domain, Removed: []domainDNSResult{}}
	if domain == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	// The apps base domain tracks the same wildcard record, so it is left in place.
	if strings.EqualFold(domain, rt.appsBaseDomain(ctx)) {
		out.Removed = []domainDNSResult{{Domain: "*." + domain, DNS: dnsResultLeftInPlace, Message: "the LAN domain is the apps base domain, so its wildcard record was left in place"}}
	} else {
		removed, err := rt.removeManagedDNSChecked(ctx, r, "", "*."+domain)
		if removed != nil {
			out.Removed = removed
		}
		if left := leftoverDNS(removed); (err != nil || len(left) > 0) && r.URL.Query().Get("force") != "true" {
			if err != nil {
				rt.logger.Error("api: lan domain: list tracked records failed", slog.String("error", err.Error()))
			}
			out.Leftover = left
			writeJSON(w, http.StatusBadGateway, out)
			return
		}
	}
	for _, key := range []string{runtimesettings.KeyIngressLANDomain, runtimesettings.KeyIngressLANAddress} {
		if _, err := rt.runtimeSettings.Reset(ctx, key); err != nil {
			rt.internalError(w, "api: lan domain: clear setting", err)
			return
		}
	}
	out.Disabled = true
	rt.nudgeReconciler()
	rt.auditNamedChange(r, auditLANDomainDisable, lanDomainAuditPath+"#"+domain, http.StatusOK)
	writeJSON(w, http.StatusOK, out)
}

// handleGetLANDomain reports the LAN domain, its address, wildcard record and certificate state.
func (rt *Router) handleGetLANDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := lanDomainStatusResponse{Domain: rt.lanDomain(ctx), Certificate: "not_applicable", NextActions: []string{}}
	out.Enabled = out.Domain != ""
	if rt.runtimeSettings != nil {
		out.Address, out.AddressAuto = rt.lanAddress(ctx)
	}
	if !out.Enabled {
		out.NextActions = append(out.NextActions, "enter a subdomain inside a zone your DNS provider manages, then run setup")
		writeJSON(w, http.StatusOK, out)
		return
	}
	zone := rt.zoneLookup(ctx, out.Domain)
	out.Provider, out.Zone = zone.Provider, strings.TrimSuffix(zone.Zone, ".")
	if !zone.Found {
		out.NextActions = append(out.NextActions, "connect a DNS provider that manages this domain: "+zone.Message)
	} else if v, found := rt.previewWildcardRecord(ctx, out.Domain); found {
		out.WildcardRecord, out.RecordValue = true, v
		if v != out.Address {
			out.NextActions = append(out.NextActions, "the wildcard record does not match the LAN address: run setup again with replace")
		}
	} else {
		out.NextActions = append(out.NextActions, "run setup with confirm to create the wildcard record")
	}
	out.Certificate = rt.previewDomainCertState(ctx, out.Domain)
	if out.Certificate == "failing" {
		out.NextActions = append(out.NextActions, "the wildcard certificate has a problem: check the domain issues and the DNS credential")
	}
	if !strings.EqualFold(rt.appsBaseDomain(ctx), out.Domain) {
		out.NextActions = append(out.NextActions, "optional: set the apps base domain to "+out.Domain+" so new apps get a name under it")
	}
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil && s.PrimaryDomain == "" {
		out.NextActions = append(out.NextActions, "optional: set the dashboard domain to a name such as dashboard."+out.Domain)
	}
	writeJSON(w, http.StatusOK, out)
}
