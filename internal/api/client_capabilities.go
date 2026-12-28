package api

import (
	"net/http"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/version"
)

const (
	clientAPIVersion   = "v1"
	envMinClientVer    = "APP_MIN_CLIENT_VERSION"
	clientCapabilities = "/api/v1/client-capabilities"
)

// minClientVersion is the oldest client release this server accepts; empty means any.
func minClientVersion() string { return strings.TrimSpace(os.Getenv(envMinClientVer)) }

type clientCapabilitiesResource struct {
	Version       string                 `json:"version"`
	APIVersion    string                 `json:"api_version"`
	MinimumClient string                 `json:"minimum_client"`
	Features      []experimental.Feature `json:"features"`
}

// handleClientCapabilities tells a native client what this server can do in one call.
func (rt *Router) handleClientCapabilities(w http.ResponseWriter, _ *http.Request) {
	// ref: ae7d2823ce91
	writeJSON(w, http.StatusOK, clientCapabilitiesResource{
		Version: version.Version, APIVersion: clientAPIVersion, MinimumClient: minClientVersion(), Features: enabledFeatures(),
	})
}
