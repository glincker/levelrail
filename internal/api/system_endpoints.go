package api

import (
	"net/http"
	"strings"
)

// systemEndpoint is one well known URL of this control plane.
type systemEndpoint struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	Path   string `json:"path"`
	URL    string `json:"url"`
	Auth   string `json:"auth"`
	Use    string `json:"use"`
}

// endpointCatalog lists the stable entry points so scripts and operators can
// discover the API surface without the docs. Auth names the credential class.
func endpointCatalog(base string) []systemEndpoint {
	// ref: f276871e4354
	base = strings.TrimRight(base, "/")
	rows := []systemEndpoint{
		{"health", "GET", "/healthz", "", "none", "process is up"},
		{"ready", "GET", "/readyz", "", "none", "ready to serve"},
		{"openapi", "GET", "/api/v1/openapi.json", "", "token", "full API description"},
		{"changes", "GET", "/api/v1/events/changes", "", "token", "stream of resource changes"},
		{"metrics", "GET", "/metrics", "", "token", "Prometheus metrics"},
		{"mcp", "POST", "/mcp", "", "token", "assistant tool server"},
	}
	for i := range rows {
		rows[i].URL = base + rows[i].Path
	}
	return rows
}

// requestBase rebuilds the public base URL from the request, trusting only the
// connection scheme and Host the proxy already validated.
func requestBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// handleSystemEndpoints handles GET /api/v1/system/endpoints.
func (rt *Router) handleSystemEndpoints(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"endpoints": endpointCatalog(requestBase(r))})
}
