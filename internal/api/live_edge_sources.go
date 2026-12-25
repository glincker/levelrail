package api

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// PublishEdgeSettings hands the saved GeoIP database and bot list to the request path. It runs after
// a change and on every ingress pass, so a value written by any other path is picked up too.
func PublishEdgeSettings(ctx context.Context, rs *runtimesettings.Service) {
	// ref: 914c565ef3e5
	if rs == nil {
		return
	}
	// A value that cannot be read leaves the one in force, never the weaker built-in one.
	if path, saved, err := rs.Saved(ctx, runtimesettings.KeyIngressGeoIPDatabase); err == nil {
		ingress.UseGeoDatabase(path, saved)
	}
	if bots, _, err := rs.SavedList(ctx, runtimesettings.KeyIngressBotAgents); err == nil {
		trafficpolicy.PublishBotAgents(bots)
	}
}

// SavedTrustedProxies is the saved trusted proxy list with its shorthand expanded. saved is false
// while the environment or the edge settings decide. A saved empty list is non-nil: it trusts nobody.
func SavedTrustedProxies(ctx context.Context, rs *runtimesettings.Service) (entries []string, saved bool, err error) {
	items, saved, err := rs.SavedList(ctx, runtimesettings.KeyIngressTrustedProxies)
	if err != nil || !saved {
		return nil, false, err
	}
	if entries, err = ingress.ExpandTrustedProxies(items); err != nil {
		return nil, true, err
	}
	return append([]string{}, entries...), true, nil
}

// publishSavedTrustedProxies covers the time before the first ingress pass, when readers would
// otherwise trust the environment list.
func (rt *Router) publishSavedTrustedProxies(ctx context.Context) {
	entries, saved, err := SavedTrustedProxies(ctx, rt.runtimeSettings)
	if err != nil {
		rt.logger.Warn("api: saved trusted proxies unreadable, trusting none", slog.String("error", err.Error()))
		entries, saved = []string{}, true
	}
	if saved {
		SetResolvedTrustedProxies(entries)
	}
}

// attachBotListFallback makes the first saved bot list compare to the list it replaces.
func (rt *Router) attachBotListFallback() {
	rt.runtimeSettings.SetListFallback(runtimesettings.KeyIngressBotAgents, func() []string {
		return trafficpolicy.FallbackBotAgents(rt.domainPolicy.limits())
	})
}

// trustedProxiesSaved also answers true when the setting cannot be read, so no other writer takes over.
func (rt *Router) trustedProxiesSaved(ctx context.Context) bool {
	_, saved, err := rt.runtimeSettings.Saved(ctx, runtimesettings.KeyIngressTrustedProxies)
	return saved || err != nil
}
