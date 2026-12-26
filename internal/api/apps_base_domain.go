package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/lanname"
	"github.com/glincker/levelrail/internal/store"
)

const maxHostnameLength = 253

var hostnameLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// validateHostname accepts a lowercase DNS hostname of at least two labels,
// without a wildcard or trailing dot.
func validateHostname(h string) error {
	if h == "" || len(h) > maxHostnameLength {
		return errors.New("a hostname is required")
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return fmt.Errorf("%q needs at least two labels, for example apps.example.com", h)
	}
	for _, l := range labels {
		if !hostnameLabel.MatchString(l) {
			return fmt.Errorf("%q is not a valid hostname", h)
		}
	}
	return nil
}

// validateDNSAutomationFields checks the base domain, CNAME target and TTL of
// a settings update; the base domain must sit in a zone the provider manages.
func (rt *Router) validateDNSAutomationFields(ctx context.Context, upd ingressSettingsUpdate) (string, []string) {
	if upd.DNSTTLSeconds != nil && (*upd.DNSTTLSeconds < 0 || *upd.DNSTTLSeconds > store.MaxDNSTTLSeconds) {
		return "dns_ttl_seconds must be between 0 and 86400", nil
	}
	if upd.DNSCNAMETarget != nil {
		if t := strings.ToLower(strings.TrimSpace(*upd.DNSCNAMETarget)); t != "" {
			if err := validateHostname(t); err != nil {
				return "dns_cname_target: " + err.Error(), nil
			}
		}
	}
	if upd.AppsBaseDomain == nil {
		return "", nil
	}
	base := strings.ToLower(strings.TrimSpace(*upd.AppsBaseDomain))
	if base == "" {
		return "", nil
	}
	if err := validateHostname(base); err != nil {
		return "apps_base_domain: " + err.Error(), nil
	}
	if rt.lanDNSCovers(ctx, base) {
		return "", nil
	}
	if z := rt.zoneLookup(ctx, "app."+base); !z.Found && !rt.wildcardPointsHere(ctx, base) {
		return appsBaseUnreachableMessage(base, z), z.Zones
	}
	return "", nil
}

func appsBaseUnreachableMessage(base string, z dnsZoneResponse) string {
	return "apps_base_domain must be inside a zone your DNS provider manages: " + z.Message + ". Or point a wildcard record *." + base + " at this server first"
}

// wildcardPointsHere reports that any name under base already resolves to this server, so no provider has to add records.
func (rt *Router) wildcardPointsHere(ctx context.Context, base string) bool {
	expected := rt.advertisedPublicHost(ctx)
	if expected == "" {
		if ips := rt.detectedPublicIPs(ctx); len(ips) > 0 {
			expected = ips[0]
		}
	}
	status := rt.runDomainCheck(ctx, "*."+base, expected).Status
	return status == domainCheckStatusConnected || status == domainCheckStatusPropagating
}

func (rt *Router) appsBaseDomain(ctx context.Context) string {
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return ""
	}
	return s.AppsBaseDomain
}

func appBaseHost(app, base string) string {
	label := ingress.SanitizeDNSLabel(app)
	if label == "" || base == "" {
		return ""
	}
	return label + "." + base
}

// attachAppsBaseDomain sets req.Domains to <app>.<base>, else <app>.<lan domain>, else
// <app>.local when local names are on for new apps, for an app without a domain. It returns that host (or "").
// An IaC create whose declared host waits for its protections gets none, since it would be open.
func (rt *Router) attachAppsBaseDomain(ctx context.Context, req *appResource) string {
	if len(req.Domains) > 0 || iac.AutoDomainOff(ctx) {
		return ""
	}
	base := rt.appsBaseDomain(ctx)
	if base == "" {
		base = rt.lanDomainForNewApps(ctx)
	}
	if base == "" && rt.lanNamesForNewApps(ctx) {
		base = lanname.Zone
	}
	host := appBaseHost(req.Name, base)
	if host == "" {
		return ""
	}
	if owner, err := rt.primaryDomainOwner(ctx, host); err != nil || owner != "" {
		return ""
	}
	req.Domains = []string{host}
	return host
}

// lanDomainForNewApps is the LAN domain to name a new app under. It is empty on a public host
// with automatic names off, where a LAN name would give the app its first route on that address.
func (rt *Router) lanDomainForNewApps(ctx context.Context) string {
	lan := rt.lanDomain(ctx)
	if lan == "" {
		return ""
	}
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err != nil || (s.FallbackDomainsDisabled && hostHasPublicIPv4()) {
		return ""
	}
	return lan
}

// dnsForAutoDomain creates the record for a base-domain host. The base
// domain is root-configured, so the app creator does not need root; a
// wildcard record, when the policy asks for one, already covers the host.
func (rt *Router) dnsForAutoDomain(ctx context.Context, r *http.Request, app, host string) *domainDNSResult {
	if lanname.Supported(host) {
		return &domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "this server answers for the name on the local network, no DNS record is needed"}
	}
	if lan := rt.lanDomain(ctx); lan != "" && rt.appsBaseDomain(ctx) == "" && ingress.UnderLANDomain(host, lan) {
		return &domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "covered by the LAN domain wildcard record, no public record is created"}
	}
	if rt.lanDNSOnly(ctx, host) {
		return &domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "the connected local DNS server gets this name at its next sync"}
	}
	policy := rt.effectiveAutomation(ctx, r, nil)
	if policy.WildcardForBaseDomain {
		return &domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "covered by the wildcard record for the apps base domain"}
	}
	if !policy.AutoDNS {
		return &domainDNSResult{Domain: host, DNS: dnsResultSkipped, Message: "automatic DNS is off"}
	}
	d, undo := rt.applyDomainDNS(ctx, r, app, host, dnsOpts{Mode: dnsModeAuto, CanWrite: true})
	d = rt.keepDNSUndo(ctx, app, host, d, undo)
	return &d
}

type baseDomainBackfillRequest struct {
	Confirm bool `json:"confirm"`
}

type baseDomainBackfillItem struct {
	App    string           `json:"app"`
	Domain string           `json:"domain"`
	Status string           `json:"status"`
	DNS    *domainDNSResult `json:"dns,omitempty"`
}

type baseDomainBackfillResponse struct {
	DryRun     bool                     `json:"dry_run"`
	BaseDomain string                   `json:"base_domain"`
	Items      []baseDomainBackfillItem `json:"items"`
}

// handleBackfillBaseDomain handles POST
// /api/v1/settings/ingress/apps-base-domain/backfill (root): a dry run unless
// confirm is true, attaching <app>.<base> to existing apps with no domain.
func (rt *Router) handleBackfillBaseDomain(w http.ResponseWriter, r *http.Request) {
	var req baseDomainBackfillRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, goLiveBodyLimit)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	base := rt.appsBaseDomain(r.Context())
	if base == "" {
		writeError(w, http.StatusBadRequest, "set the apps base domain first")
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: backfill base domain: list apps", err)
		return
	}
	editor, canEdit := rt.apps.(serviceDomainsEditor)
	resp := baseDomainBackfillResponse{DryRun: !req.Confirm, BaseDomain: base, Items: []baseDomainBackfillItem{}}
	for _, svc := range svcs {
		if len(svc.Domains) > 0 {
			continue
		}
		host := appBaseHost(svc.Name, base)
		item := baseDomainBackfillItem{App: svc.Name, Domain: host, Status: "planned"}
		if owner, err := rt.primaryDomainOwner(r.Context(), host); err != nil || owner != "" {
			item.Status = "skipped: domain is already used"
			resp.Items = append(resp.Items, item)
			continue
		}
		if req.Confirm && canEdit {
			if err := rt.appLockError(r.Context(), svc.Name); err != nil {
				item.Status = "skipped: " + err.Error()
				resp.Items = append(resp.Items, item)
				continue
			}
			_, _, err := editor.EditServiceDomains(r.Context(), svc.Name, func(cur []string) ([]string, error) {
				return applyDomainEdit(cur, []string{host}, nil)
			})
			if err != nil {
				item.Status = "failed: " + err.Error()
				resp.Items = append(resp.Items, item)
				continue
			}
			item.Status = "attached"
			item.DNS = rt.dnsForAutoDomain(r.Context(), r, svc.Name, host)
		}
		resp.Items = append(resp.Items, item)
	}
	if req.Confirm {
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, resp)
}
