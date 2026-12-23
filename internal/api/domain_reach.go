package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

const maxDomainReachBody = 4 << 10

// DomainReachStore keeps each domain's reach override and last detection.
type DomainReachStore interface {
	GetDomainReach(ctx context.Context, domain string) (store.DomainReach, error)
	SetDomainReachOverride(ctx context.Context, domain, mode string) error
	ListDomainReach(ctx context.Context) ([]store.DomainReach, error)
}

type domainReachResource struct {
	Domain     string     `json:"domain"`
	Mode       string     `json:"mode"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason"`
	Suggestion string     `json:"suggestion,omitempty"`
	DetectedAt *time.Time `json:"detected_at,omitempty"`
}

type domainReachRequest struct {
	Mode    string `json:"mode"`
	DryRun  bool   `json:"dry_run,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
}

type domainReachChange struct {
	Applied         bool                `json:"applied"`
	Plan            string              `json:"plan"`
	ConfirmRequired bool                `json:"confirm_required,omitempty"`
	Reach           domainReachResource `json:"reach"`
}

type domainReachRefused struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

var domainReachPlans = map[domainreach.Mode]string{
	domainreach.Tunnel:       "an internal certificate is served here and no public certificate authority is contacted; the tunnel serves the public certificate",
	domainreach.Tailnet:      "an internal certificate is served here and no public certificate authority is contacted; only devices on your tailnet reach the site",
	domainreach.Direct:       "a public certificate is ordered from the certificate authority over ports 80 or 443",
	domainreach.DNS01:        "a public certificate is ordered through the DNS provider; this does not make the site reachable",
	domainreach.Undetermined: "detection runs again; until there is evidence the domain is handled as direct",
}

// reachDomain resolves ?domain= and checks the caller may see it; "" means a response was written.
func (rt *Router) reachDomain(w http.ResponseWriter, r *http.Request) string {
	// ref: 73711e97df0b
	r.SetPathValue("domain", r.URL.Query().Get("domain"))
	app, domain := rt.diagnoseOwner(w, r)
	if app == "" {
		return ""
	}
	return domain
}

// reachBlocked names the state that wins over reach mode, if any.
func (rt *Router) reachBlocked(ctx context.Context, domain string) (string, error) {
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return "", err
	}
	if s.TLSTerminatedUpstream {
		return domainreach.ReasonUpstreamTLS, nil
	}
	if rt.domainTLSCert != nil {
		custom, err := rt.customTLSCertDomains(ctx)
		if err != nil {
			return "", err
		}
		if custom[domain] {
			return domainreach.ReasonCustomCert, nil
		}
	}
	return "", nil
}

func reachResource(row store.DomainReach, blocked string, publicCert bool) domainReachResource {
	res := domainreach.Detect(domainreach.Facts{
		Override: domainreach.Mode(row.Override), Previous: domainreach.Mode(row.Detected), Blocked: blocked, PublicCert: publicCert,
		TailnetAddress: domainreach.Mode(row.Detected) == domainreach.Tailnet || tailnet.IsName(row.Domain),
	})
	out := domainReachResource{Domain: row.Domain, Mode: string(res.Mode), Source: res.Source, Reason: res.Reason, Suggestion: string(res.Suggestion)}
	if !row.DetectedAt.IsZero() {
		out.DetectedAt = &row.DetectedAt
	}
	return out
}

func (rt *Router) loadReach(w http.ResponseWriter, r *http.Request) (row store.DomainReach, blocked string, ok bool) {
	domain := rt.reachDomain(w, r)
	if domain == "" {
		return row, "", false
	}
	row, err := rt.domainReach.GetDomainReach(r.Context(), domain)
	if err == nil {
		blocked, err = rt.reachBlocked(r.Context(), domain)
	}
	if err != nil {
		rt.internalError(w, "api: domain reach: read", err)
		return row, "", false
	}
	return row, blocked, true
}

// handleGetDomainReach returns how visitors reach one domain (?domain=),
// with the source of that mode and the reason.
func (rt *Router) handleGetDomainReach(w http.ResponseWriter, r *http.Request) {
	row, blocked, ok := rt.loadReach(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, reachResource(row, blocked, rt.publicCertSet(r.Context())[strings.ToLower(row.Domain)]))
}

// handleSetDomainReach sets or previews the reach mode of one domain (?domain=).
// "auto" returns it to detection.
func (rt *Router) handleSetDomainReach(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[domainReachRequest](w, r, maxDomainReachBody, decodeStrict())
	if !ok {
		return
	}
	mode := domainreach.Mode(strings.ToLower(strings.TrimSpace(req.Mode)))
	if mode != domainreach.Auto && !domainreach.Settable(mode) {
		writeError(w, http.StatusBadRequest, "mode must be auto, direct, tunnel, tailnet or dns01")
		return
	}
	row, blocked, ok := rt.loadReach(w, r)
	if !ok {
		return
	}
	ctx, domain := r.Context(), row.Domain
	if refused := rt.refuseReach(ctx, domain, mode, blocked); refused != nil {
		writeJSON(w, http.StatusConflict, refused)
		return
	}

	next := store.DomainReach{Domain: domain}
	override := ""
	if mode != domainreach.Auto {
		next, override = row, string(mode)
		next.Override = override
	}
	public := rt.publicCertSet(ctx)[strings.ToLower(domain)]
	before, after := reachResource(row, blocked, public), reachResource(next, blocked, public)
	leavingPrivate := domainreach.Private(domainreach.Mode(before.Mode)) && !domainreach.Private(domainreach.Mode(after.Mode))
	out := domainReachChange{Plan: domainReachPlans[domainreach.Mode(after.Mode)], ConfirmRequired: leavingPrivate, Reach: after}
	if req.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if leavingPrivate && !req.Confirm {
		writeJSON(w, http.StatusConflict, domainReachRefused{Error: "leaving " + before.Mode + " mode contacts a public certificate authority; send confirm to proceed", Code: "confirm_required"})
		return
	}
	if err := rt.domainReach.SetDomainReachOverride(ctx, domain, override); err != nil {
		rt.internalError(w, "api: domain reach: write", err)
		return
	}
	cutoverCache.Lock()
	delete(cutoverCache.m, domain)
	cutoverCache.Unlock()
	rt.nudgeReconciler()
	out.Applied, out.ConfirmRequired = true, false
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) refuseReach(ctx context.Context, domain string, mode domainreach.Mode, blocked string) *domainReachRefused {
	switch {
	case mode == domainreach.Auto:
		return nil
	case blocked != "":
		return &domainReachRefused{Error: "reach mode does not apply to this domain: " + blocked, Code: blocked}
	case mode == domainreach.Direct && tailnet.IsName(domain):
		return &domainReachRefused{Error: "a tailnet name cannot get a public certificate here; Tailscale issues it", Code: "tailnet_name"}
	case mode == domainreach.Direct && strings.HasPrefix(domain, "*."):
		return &domainReachRefused{Error: "a wildcard certificate needs dns01 or tunnel", Code: "wildcard_direct"}
	case mode != domainreach.DNS01:
		return nil
	case rt.dns01ProviderCheck == nil || !rt.dns01ProviderCheck(ctx):
		return &domainReachRefused{Error: "no DNS provider is connected", Code: "no_dns_provider"}
	}
	if z := rt.zoneLookup(ctx, strings.TrimPrefix(domain, "*.")); !z.Found {
		return &domainReachRefused{Error: "the connected DNS provider does not manage the zone for " + domain, Code: "zone_not_managed"}
	}
	return nil
}
