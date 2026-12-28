package api

import "net/http"

// handleClientOverview returns the phone overview for any client, with the same scoping.
// It serves GET /api/v1/overview without the mobile beta gate.
func (rt *Router) handleClientOverview(w http.ResponseWriter, r *http.Request) {
	// ref: 82807cf8c6e9
	rt.handleMobileOverview(w, r)
}
