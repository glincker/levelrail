package api

import "net/http"

// registerPageBundleRoutes serves one request per page: each fixed path is
// replayed as the caller through the full chain, so every entry keeps its own gates.
func (rt *Router) registerPageBundleRoutes(mux *http.ServeMux) []*shellLive {
	// ref: 594395775af6
	app := &shellLive{timeout: rt.shellLiveSectionTimeout, maxBytes: rt.shellLiveMaxEntryBytes, slowSkip: rt.shellLiveSlowSkip, bundleReplays: rt.shellLiveBundleReplays, totalReplays: rt.shellLiveTotalReplays, paths: appBundlePaths}
	home := &shellLive{timeout: rt.shellLiveSectionTimeout, maxBytes: rt.shellLiveMaxEntryBytes, slowSkip: rt.shellLiveSlowSkip, bundleReplays: rt.shellLiveBundleReplays, totalReplays: rt.shellLiveTotalReplays, paths: homeBundleList}
	// App overview bundle: fixed reads for one app, each replayed as the caller with its own gates.
	mux.HandleFunc("GET /api/v1/apps/{name}/bundle", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, app.handle))
	// Home bundle: fixed reads for the home page, each replayed as the caller with its own gates.
	mux.HandleFunc("GET /api/v1/home/bundle", rt.requireAbility(AbilityRead, home.handle))
	return []*shellLive{app, home}
}
