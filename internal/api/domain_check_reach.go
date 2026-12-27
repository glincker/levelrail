package api

import (
	"context"
	"slices"

	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/privateaccess"
	"github.com/glincker/levelrail/internal/standalone"
)

// privateTargets are this server's tailnet addresses, preferred one first, that a tailnet
// domain must point at, so its check can turn green. None means the public address applies.
func (rt *Router) privateTargets(ctx context.Context, domain string) []string {
	// ref: 955f7bde3382
	if rt.domainReach == nil {
		return nil
	}
	row, err := rt.domainReach.GetDomainReach(ctx, domain)
	if err != nil {
		rt.logger.WarnContext(ctx, "api: domain check: read reach", "error", err.Error())
		return nil
	}
	if reachResource(row, "", false).Mode != string(domainreach.Tailnet) {
		return nil
	}
	links, _, _ := rt.privateAccessLink(ctx)
	for _, l := range links {
		if l.Kind == privateaccess.KindTailscale {
			return l.Addresses
		}
	}
	return nil
}

// appPrivateTargets is privateTargets for a domain the caller typed. An app that does not
// own the domain gets none, so the check cannot be used to read this server's tailnet address.
func (rt *Router) appPrivateTargets(ctx context.Context, name, domain string) []string {
	targets := rt.privateTargets(ctx, domain)
	if len(targets) == 0 || !rt.scopeOwnsDomain(ctx, name, domain) {
		return nil
	}
	return targets
}

func (rt *Router) scopeOwnsDomain(ctx context.Context, name, domain string) bool {
	if name == standalone.Scope {
		owns, err := rt.standaloneOwns(ctx, domain)
		return err == nil && owns
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return false
	}
	if rt.domainBelongsTo(ctx, svc, domain, nil) {
		return true
	}
	owners, err := rt.domainOwners(ctx)
	return err == nil && slices.Contains(owners[domain], name)
}
