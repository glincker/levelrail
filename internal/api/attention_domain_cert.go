package api

import (
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"

	"github.com/glincker/levelrail/internal/attention"
)

const kindDomainCertFailed = "domain_cert_failed"

// domainCertAttentionItems lists domains that never got a certificate. A failed
// renewal has a stored certificate, which the expiry items already cover.
func (rt *Router) domainCertAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 2a83bc7715d6
	if rt.domains == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: domain owners failed", slog.String("error", err.Error()))
		return nil
	}
	failures := map[string]*acmeFailureResource{}
	for domain := range owners {
		if f := acmeFailureFor(domain); f != nil && !f.Renewal {
			failures[domain] = f
		}
	}
	if len(failures) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: domain certificate visibility failed", slog.String("error", err.Error()))
		return nil
	}
	snap := rt.tlsSnapshot(ctx)
	var items []attention.Item
	for _, domain := range slices.Sorted(maps.Keys(failures)) {
		if snap.Suppressed(domain) || !certVisible(domain, nil, owners, canSee) {
			continue
		}
		detail := "The certificate authority refused it: " + attention.SafeErrorText(failures[domain].Error)
		it := feedItem(attention.Critical, kindDomainCertFailed, domain, detail, map[string]string{"app": owners[domain][0], "reason": failures[domain].Reason})
		it.Title = domain + " has no HTTPS certificate"
		it.Action = "Open the domain, fix the reported problem and request the certificate again, or run: " +
			rt.cliName() + " domains diagnose " + attention.ShellArg(domain)
		it.Link = "/domains/" + url.PathEscape(domain)
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
