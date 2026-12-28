package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/hetznerhub"
)

const domainFirewallFixBodyLimit = 1 << 12

type domainFirewallFixResponse struct {
	Domain  string `json:"domain"`
	Applied bool   `json:"applied"`
	cloudconn.PortFix
}

func (rt *Router) registerDomainFirewallFixRoutes(mux *http.ServeMux) {
	// ref: 54f876dd0f22
	// Previews which inbound 80 and 443 rules the cloud firewall of this server lacks.
	mux.HandleFunc("GET /api/v1/domains/{domain}/firewall-fix", rt.requireAbility(AbilityRoot, rt.handleDomainFirewallPlan))
	// Adds the missing 80 and 443 rules; confirm must equal the domain and the preview must still hold.
	mux.HandleFunc("POST /api/v1/domains/{domain}/firewall-fix", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleDomainFirewallApply)))
}

// portFixHubs returns only the connected clouds, so an unused provider is never reported as unreadable.
func (rt *Router) portFixHubs(ctx context.Context) (hz cloudconn.PortFixHetzner, do cloudconn.PortFixDigitalOcean) {
	if rt.hetznerHub != nil {
		if st, err := rt.hetznerHub.Status(ctx); err != nil {
			rt.logger.Warn("api: firewall fix: hetzner status", slog.String("error", err.Error()))
		} else if st.Connected {
			hz = rt.hetznerHub
		}
	}
	if rt.digitalOceanHub != nil {
		if st, err := rt.digitalOceanHub.Status(ctx); err != nil {
			rt.logger.Warn("api: firewall fix: digitalocean status", slog.String("error", err.Error()))
		} else if st.Connected {
			do = rt.digitalOceanHub
		}
	}
	return hz, do
}

func (rt *Router) domainPortFix(w http.ResponseWriter, r *http.Request, domain string) (cloudconn.PortFix, bool) {
	hz, do := rt.portFixHubs(r.Context())
	plan, err := cloudconn.PlanPortFix(r.Context(), rt.serverPublicIPs(r.Context()), hz, do)
	if err != nil {
		rt.portFixError(w, "api: firewall fix plan: "+domain, plan.Provider, err)
		return cloudconn.PortFix{}, false
	}
	return plan, true
}

func (rt *Router) portFixError(w http.ResponseWriter, msg, provider string, err error) {
	var hzErr *hetznerhub.APIError
	var doErr *dohub.APIError
	switch {
	case provider == hetznerhub.Provider || errors.As(err, &hzErr):
		rt.hetznerWriteError(w, msg, err)
	case provider == dohub.Provider || errors.As(err, &doErr):
		rt.digitalOceanWriteError(w, msg, err)
	default:
		rt.internalError(w, msg, err)
	}
}

func (rt *Router) handleDomainFirewallPlan(w http.ResponseWriter, r *http.Request) {
	app, domain := rt.diagnoseOwner(w, r)
	if app == "" {
		return
	}
	plan, ok := rt.domainPortFix(w, r, domain)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, domainFirewallFixResponse{Domain: domain, PortFix: plan})
}

func (rt *Router) handleDomainFirewallApply(w http.ResponseWriter, r *http.Request) {
	app, domain := rt.diagnoseOwner(w, r)
	if app == "" {
		return
	}
	req, ok := decodeJSON[struct {
		Confirm string `json:"confirm"`
		// The rest repeats the preview, so nothing else is opened than what was shown.
		FirewallID string `json:"firewall_id"`
		Missing    []int  `json:"missing_ports"`
		SharedWith int    `json:"shared_with"`
	}](w, r, domainFirewallFixBodyLimit)
	if !ok {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.Confirm), domain) {
		writeError(w, http.StatusBadRequest, "confirm must equal the domain")
		return
	}
	plan, ok := rt.domainPortFix(w, r, domain)
	if !ok {
		return
	}
	if plan.Status != cloudconn.PortFixMissing {
		writeError(w, http.StatusConflict, "no cloud firewall rule is missing for this server")
		return
	}
	if !plan.Same(req.FirewallID, req.Missing, req.SharedWith) {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the cloud firewall changed since the preview, look at it again")
		return
	}
	hz, do := rt.portFixHubs(r.Context())
	err := plan.Apply(r.Context(), hz, do)
	switch plan.Provider {
	case hetznerhub.Provider:
		rt.auditHetznerWrite(r, auditHetznerRules, hetznerResource{Kind: hetznerhub.KindFirewalls, ID: plan.FirewallID, Name: plan.FirewallName}, err)
	case dohub.Provider:
		rt.auditDigitalOceanWrite(r, auditDigitalOceanRules, digitalOceanResource{Kind: dohub.KindFirewalls, ID: plan.FirewallID, Name: plan.FirewallName}, err)
	}
	if err != nil {
		rt.portFixError(w, "api: firewall fix apply: "+domain, plan.Provider, err)
		return
	}
	writeJSON(w, http.StatusOK, domainFirewallFixResponse{Domain: domain, Applied: true, PortFix: plan})
}
