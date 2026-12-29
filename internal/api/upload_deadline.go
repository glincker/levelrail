package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// extendUploadDeadline lets an authorized upload take longer than the server's ReadTimeout to send its body.
// Call it after the authorization and size checks, just before the body is read.
func (rt *Router) extendUploadDeadline(w http.ResponseWriter, r *http.Request) {
	// ref: fbf95c45758a
	extendReadDeadline(w, rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyImageUploadTimeout))
}

// extendReadDeadline is a silent no-op when a response writer wrapper has no Unwrap.
func extendReadDeadline(w http.ResponseWriter, d time.Duration) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
}
