package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// extendUploadDeadline lets an authorized upload take longer than the server's ReadTimeout to send its body.
// Call it after the authorization and size checks, just before the body is read.
func (rt *Router) extendUploadDeadline(w http.ResponseWriter, r *http.Request) {
	// ref: fbf95c45758a
	extendReadDeadline(w, rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyImageUploadTimeout))
}

// isBodyUpload lists the routes whose handlers extend the read time for their own bodies.
func isBodyUpload(r *http.Request) bool {
	bucketObject := r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/storage/buckets/") && strings.HasSuffix(r.URL.Path, "/objects")
	return bucketObject || isImageUpload(r) || isSourceUpload(r) || isComposeUpload(r) || isAppBundleImport(r) ||
		isVolumeImport(r) || isVolumeFileWrite(r) || isContainerFileWrite(r) || isAssetObjectUpload(r) ||
		isSourceMapUpload(r) || isDatabaseImport(r)
}

// extendReadDeadline is a silent no-op when a response writer wrapper has no Unwrap.
func extendReadDeadline(w http.ResponseWriter, d time.Duration) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
}
