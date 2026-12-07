package api

import "net/http"

// registerShellRoutes returns the aggregates so Handler can hand them the
// full middleware chain once that chain is built.
func (rt *Router) registerShellRoutes(mux *http.ServeMux) (*shellOverview, *shellLive) {
	s := &shellOverview{timeout: rt.shellSectionTimeout}
	// Shell bootstrap: each section is replayed as the caller, so it only holds what they can already read.
	mux.HandleFunc("GET /api/v1/shell", rt.requireAbility(AbilityRead, s.handleShellOverview))
	live := &shellLive{timeout: rt.shellLiveSectionTimeout, maxBytes: rt.shellLiveMaxEntryBytes, slowSkip: rt.shellLiveSlowSkip, bundleReplays: rt.shellLiveBundleReplays, totalReplays: rt.shellLiveTotalReplays}
	// Shell background bundle: a fixed list of reads, each replayed as the caller with its own gates.
	mux.HandleFunc("GET /api/v1/shell/live", rt.requireAbility(AbilityRead, live.handle))
	return s, live
}
