package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/dnszones"
)

// Step states of the preview domain credential check.
const (
	pvCheckOK      = "ok"
	pvCheckFailed  = "failed"
	pvCheckSkipped = "skipped"
)

const previewProbeLabel = "_levelrail-probe"

type previewCheckStep struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	NextAction string `json:"next_action,omitempty"`
}

type previewDomainCheckResponse struct {
	Domain   string             `json:"domain"`
	Provider string             `json:"provider,omitempty"`
	Zone     string             `json:"zone,omitempty"`
	OK       bool               `json:"ok"`
	Steps    []previewCheckStep `json:"steps"`
	// ZonesSeen helps when the zone is not on the account.
	ZonesSeen []string `json:"zones_seen,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
	// LeftoverProbe is the probe record the user must remove when the cleanup failed.
	LeftoverProbe string `json:"leftover_probe,omitempty"`
}

type previewCheckRun struct {
	out   *previewDomainCheckResponse
	prior bool
}

func (c *previewCheckRun) add(id, status, reason, next string) {
	c.out.Steps = append(c.out.Steps, previewCheckStep{ID: id, Status: status, Reason: reason, NextAction: next})
	if status == pvCheckFailed {
		c.prior = true
	}
}

func (c *previewCheckRun) skip(id, reason string) { c.add(id, pvCheckSkipped, reason, "") }

// accessFailure turns a provider error into fixed text so no provider message or token leaks.
func accessFailure(err error, need string) (reason, next string) {
	var cf *dnszones.CloudflareError
	if errors.As(err, &cf) && cf.Status == http.StatusTooManyRequests {
		return "the provider rate limited the request", "wait a minute and run the check again"
	}
	switch dnszones.ClassifyAccessError(err) {
	case dnszones.AccessInvalid:
		return "the token was rejected as invalid or expired", "create a new token and save it again"
	case dnszones.AccessDenied:
		return "the token is missing a permission: " + need, "edit the token and add " + need
	case dnszones.AccessUnreachable:
		return "the provider did not answer in time", "check the network and run the check again"
	}
	return "the provider returned an error", "run the check again, then check the provider status page"
}

func probeValue() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "levelrail-probe-" + hex.EncodeToString(b), nil
}

// handlePreviewDomainCheck handles POST /api/v1/settings/previews/domain/check (root). It changes
// no customer record: the only write is a unique TXT probe that is removed again.
func (rt *Router) handlePreviewDomainCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, goLiveBodyLimit)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	domain := strings.Trim(strings.ToLower(strings.TrimSpace(req.Domain)), ".")
	if err := validateHostname(domain); err != nil {
		writeError(w, http.StatusBadRequest, "domain: "+err.Error())
		return
	}
	run := &previewCheckRun{out: &previewDomainCheckResponse{Domain: domain, Steps: []previewCheckStep{}}}
	rt.runPreviewDomainCheck(r, domain, run)
	run.out.OK = !run.prior
	writeJSON(w, http.StatusOK, run.out)
}

func (rt *Router) runPreviewDomainCheck(r *http.Request, domain string, run *previewCheckRun) {
	ctx := r.Context()
	providers, err := rt.zoneProviders(ctx)
	if err != nil || len(providers) == 0 {
		run.add("credential", pvCheckFailed, "no DNS provider credential is connected", "connect Cloudflare or Route 53 under DNS settings")
		for _, id := range []string{"token", "zones", "zone", "dns_edit"} {
			run.skip(id, "no credential to check")
		}
		return
	}
	names := providerNames(providers)
	chosen, zones, zonesErr := rt.pickCheckProvider(ctx, providers, names, domain)
	p := providers[chosen]
	run.out.Provider = chosen
	run.add("credential", pvCheckOK, "a "+chosen+" credential is connected", "")

	if tv, ok := p.(dnszones.TokenVerifier); ok {
		vctx, cancel := context.WithTimeout(ctx, dnsVerifyTimeout)
		err := tv.VerifyToken(vctx)
		cancel()
		if err != nil {
			reason, next := accessFailure(err, "Zone:Zone:Read")
			run.add("token", pvCheckFailed, reason, next)
			for _, id := range []string{"zones", "zone", "dns_edit"} {
				run.skip(id, "the token check failed")
			}
			return
		}
		run.add("token", pvCheckOK, "the token is valid and active", "")
	} else {
		run.skip("token", "this provider has no separate token check, the zone list proves access")
	}

	if zonesErr != nil {
		reason, next := accessFailure(zonesErr, zoneReadPermission(chosen))
		run.add("zones", pvCheckFailed, reason, next)
		run.skip("zone", "the zone list failed")
		run.skip("dns_edit", "the zone list failed")
		return
	}
	run.add("zones", pvCheckOK, "zones can be listed", "")
	z, found := bestZone(zones, domain)
	if !found {
		for _, zn := range zones {
			run.out.ZonesSeen = append(run.out.ZonesSeen, zn.Name)
		}
		run.add("zone", pvCheckFailed, "no zone for this domain is on the account", "add the zone to the account or use a domain inside one of the zones listed")
		run.skip("dns_edit", "no zone to write to")
		return
	}
	run.out.Zone = z.Name
	run.add("zone", pvCheckOK, "the zone "+z.Name+" is on the account", "")
	rt.probeDNSEdit(r, p, z, domain, run)
}

// pickCheckProvider prefers the provider that holds the domain's zone so a second connected
// provider does not mask the answer.
func (rt *Router) pickCheckProvider(ctx context.Context, providers map[string]dnszones.Provider, names []string, domain string) (string, []dnszones.Zone, error) {
	var firstZones []dnszones.Zone
	var firstErr error
	for i, n := range names {
		lctx, cancel := context.WithTimeout(ctx, dnsVerifyTimeout)
		zs, err := providers[n].ListZones(lctx)
		cancel()
		if i == 0 {
			firstZones, firstErr = zs, err
		}
		if err == nil {
			if _, ok := bestZone(zs, domain); ok {
				return n, zs, nil
			}
		}
	}
	return names[0], firstZones, firstErr
}

func zoneReadPermission(provider string) string {
	if provider == dnszones.ProviderRoute53 {
		return "route53:ListHostedZones"
	}
	return "Zone:Zone:Read"
}

func dnsEditPermission(provider string) string {
	if provider == dnszones.ProviderRoute53 {
		return "route53:ChangeResourceRecordSets"
	}
	return "Zone:DNS:Edit"
}

func bestZone(zones []dnszones.Zone, host string) (dnszones.Zone, bool) {
	var best dnszones.Zone
	for _, z := range zones {
		if (host == z.Name || strings.HasSuffix(host, "."+z.Name)) && len(z.Name) > len(best.Name) && !z.Private {
			best = z
		}
	}
	return best, best.ID != ""
}

// probeDNSEdit writes a unique TXT at _levelrail-probe.<domain> and always tries to remove it.
// A name that already has any record is never written, so no existing record can be changed.
func (rt *Router) probeDNSEdit(r *http.Request, p dnszones.Provider, z dnszones.Zone, domain string, run *previewCheckRun) {
	ctx := r.Context()
	fqdn := previewProbeLabel + "." + domain
	rel := dnszones.RelativeName(fqdn, z.Name)

	lctx, cancel := context.WithTimeout(ctx, dnsVerifyTimeout)
	existing, err := p.ListRecordSets(lctx, z)
	cancel()
	if err != nil {
		reason, next := accessFailure(err, dnsEditPermission(p.Name()))
		run.add("dns_edit", pvCheckFailed, reason, next)
		return
	}
	for _, e := range existing {
		if dnszones.NormalizeDomain(e.Name) == rel {
			run.add("dns_edit", pvCheckFailed, "a record already exists at "+fqdn+", so the probe was not written", "remove that record and run the check again")
			return
		}
	}
	val, err := probeValue()
	if err != nil {
		run.add("dns_edit", pvCheckFailed, "could not create a unique probe value", "run the check again")
		return
	}
	rs, err := dnszones.Normalize(dnszones.RecordSet{Name: rel, Type: "TXT", Values: []string{val}}, z.Name, dnsDefaultTTL())
	if err != nil {
		run.add("dns_edit", pvCheckFailed, "the probe name is not valid for this zone", "use a shorter domain")
		return
	}
	wctx, wcancel := context.WithTimeout(ctx, dnsVerifyTimeout)
	werr := p.UpsertRecordSet(wctx, z, rs)
	wcancel()
	if werr == nil {
		rt.auditDNS(r, auditDNSRecordCreate, z, rel+"/TXT probe", http.StatusCreated)
	}
	// The delete outlives a cancelled request so a probe is never left behind by a dropped client.
	dctx, dcancel := context.WithTimeout(context.WithoutCancel(ctx), dnsVerifyTimeout)
	derr := p.DeleteRecordSet(dctx, z, rs.Key())
	dcancel()
	if werr == nil && derr == nil {
		rt.auditDNS(r, auditDNSRecordDelete, z, rel+"/TXT probe", http.StatusOK)
	}
	if werr != nil {
		reason, next := accessFailure(werr, dnsEditPermission(p.Name()))
		run.add("dns_edit", pvCheckFailed, reason, next)
		return
	}
	run.add("dns_edit", pvCheckOK, "a probe record was written and removed", "")
	if derr != nil {
		run.out.LeftoverProbe = fqdn
		run.out.Warnings = append(run.out.Warnings, "the probe record could not be removed, delete the TXT record "+fqdn+" by hand")
	}
}
