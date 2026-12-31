package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/lazyre"
)

const (
	cloudflareRegistrarBodyLimit = 1 << 14
	cloudflareRegistrarReason    = "turns off auto renew or unlocks the domain, so it can expire or be transferred away"
)

var cloudflareDomainRE = lazyre.New(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

type cloudflareRegistrarView struct {
	Name      string  `json:"name"`
	ZoneID    *string `json:"zone_id"`
	ExpiresAt string  `json:"expires_at"`
	AutoRenew bool    `json:"auto_renew"`
	Locked    bool    `json:"locked"`
	Privacy   bool    `json:"privacy"`
	Status    string  `json:"status"`
}

func registrarView(d cloudflarehub.RegistrarDomain, zones map[string]string) cloudflareRegistrarView {
	// ref: 2f439c80e0e0
	v := cloudflareRegistrarView{Name: d.Name, AutoRenew: d.AutoRenew, Locked: d.Locked, Privacy: d.Privacy, Status: d.Status}
	if !d.ExpiresAt.IsZero() {
		v.ExpiresAt = d.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if id, ok := zones[strings.ToLower(d.Name)]; ok {
		v.ZoneID = &id
	}
	return v
}

func (rt *Router) cloudflareRegistrarClient(w http.ResponseWriter, r *http.Request) (*cloudflarehub.Registrar, *cloudflarehub.Console, bool) {
	tok, ok := rt.cloudflareRawToken(w, r)
	if !ok {
		return nil, nil, false
	}
	acct := rt.cloudflareAccountID(r.Context())
	if acct == "" {
		writeCloudflareError(w, http.StatusConflict, "account_unknown", rt.cloudflareAccountHint(r.Context()))
		return nil, nil, false
	}
	c := rt.workersConsole(tok)
	return &cloudflarehub.Registrar{C: c, AccountID: acct}, c, true
}

func (rt *Router) handleListCloudflareRegistrar(w http.ResponseWriter, r *http.Request) {
	reg, c, ok := rt.cloudflareRegistrarClient(w, r)
	if !ok {
		return
	}
	list, err := reg.List(r.Context())
	if err != nil {
		rt.workersError(w, "api: cloudflare registrar: list", err)
		return
	}
	// A token without zone read still lists domains, just without the zone link.
	zones, zerr := c.ZoneIDs(r.Context())
	if zerr != nil {
		zones = nil
	}
	out := make([]cloudflareRegistrarView, 0, len(list))
	for _, d := range list {
		out = append(out, registrarView(d, zones))
	}
	writeJSON(w, http.StatusOK, map[string]any{"domains": out})
}

type cloudflareRegistrarRequest struct {
	AutoRenew *bool `json:"auto_renew"`
	Locked    *bool `json:"locked"`
	DryRun    bool  `json:"dry_run"`
}

func (rt *Router) handleUpdateCloudflareRegistrar(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(r.PathValue("name"))
	if !cloudflareDomainRE.MatchString(name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_domain", "the domain name is not valid")
		return
	}
	req, ok := decodeJSON[cloudflareRegistrarRequest](w, r, cloudflareRegistrarBodyLimit)
	if !ok {
		return
	}
	if req.AutoRenew == nil && req.Locked == nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "set auto_renew or locked")
		return
	}
	reg, _, ok := rt.cloudflareRegistrarClient(w, r)
	if !ok {
		return
	}
	cur, err := reg.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, cloudflarehub.ErrNotFound) {
			writeCloudflareError(w, http.StatusNotFound, "domain_not_found", "no such domain on this account")
			return
		}
		rt.workersError(w, "api: cloudflare registrar: read", err)
		return
	}
	// The merged state is sent whole so a request that sets one field never changes the other.
	autoRenew, locked := cur.AutoRenew, cur.Locked
	if req.AutoRenew != nil {
		autoRenew = *req.AutoRenew
	}
	if req.Locked != nil {
		locked = *req.Locked
	}
	critical := (cur.AutoRenew && !autoRenew) || (cur.Locked && !locked)
	reason := ""
	if critical {
		reason = cloudflareRegistrarReason
	}
	if wantsDryRun(r, req.DryRun) {
		plan := map[string]any{"domain": name, "auto_renew": autoRenew, "locked": locked}
		writeJSON(w, http.StatusOK, cloudflareCachePlanResult{Plan: plan, Critical: critical, StepUp: &cloudflareDNSStepUp{Required: critical, Reason: reason}})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, critical, reason) {
		return
	}
	d, err := reg.Update(r.Context(), name, cloudflarehub.RegistrarPatch{AutoRenew: &autoRenew, Locked: &locked})
	detail := map[string]any{"domain": name}
	if req.AutoRenew != nil {
		detail["auto_renew"] = *req.AutoRenew
	}
	if req.Locked != nil {
		detail["locked"] = *req.Locked
	}
	if err != nil {
		detail["failed"] = true
		rt.auditCloud(r, "cloudflare.registrar.update", detail)
		if errors.Is(err, cloudflarehub.ErrNotFound) {
			writeCloudflareError(w, http.StatusNotFound, "domain_not_found", "no such domain on this account")
			return
		}
		rt.workersError(w, "api: cloudflare registrar: update", err)
		return
	}
	rt.auditCloud(r, "cloudflare.registrar.update", detail)
	writeJSON(w, http.StatusOK, map[string]any{"domain": registrarView(d, nil)})
}
