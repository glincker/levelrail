package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/version"
)

const headerServerVersion = "X-Levelrail-Version"

// setServerVersionHeader runs only after the auth and ability gate has passed, so anonymous scanners and rejected callers never learn the build.
func setServerVersionHeader(w http.ResponseWriter) {
	if version.Version != "" {
		w.Header().Set(headerServerVersion, version.Version)
	}
}
