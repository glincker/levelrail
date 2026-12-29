package api

import (
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/peerbackup"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	// preAuthMaxBodyBytes bounds routes an anonymous caller can reach.
	preAuthMaxBodyBytes int64 = 1 << 20
)

// bodyLimitMiddleware caps request bodies before any handler decodes them, so
// an unauthenticated client cannot buffer an unbounded JSON string.
func (rt *Router) bodyLimitMiddleware(next http.Handler) http.Handler {
	enginePrefix := ""
	if rt.authEngine != nil {
		enginePrefix = rt.authEngine.Prefix()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isGitPushUpload(r.URL.Path) || isSourceUpload(r) || isComposeUpload(r) || isAssetObjectUpload(r) || isVolumeImport(r) || isDatabaseImport(r) || isSourceMapUpload(r) || isPeerBackupUpload(r) || isContainerFileWrite(r) || isVolumeFileWrite(r) || isAppBundleImport(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Body != nil && r.Body != http.NoBody {
			limit := rt.maxBodyBytes(r.Context())
			if isPreAuthPath(r.URL.Path, enginePrefix) && preAuthMaxBodyBytes < limit {
				limit = preAuthMaxBodyBytes
			}
			if isImageUpload(r) && rt.runtimeSettings != nil {
				limit = int64(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyImageUploadMaxBytes))
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// isImageUpload is a docker save archive, capped by images.upload_max_bytes instead of the JSON limit.
func isImageUpload(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/images/upload"
}

// isContainerFileWrite bodies are bounded by container_files.upload_max_mb in the handler, after auth.
func isContainerFileWrite(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/apps/")
	if !ok || r.Method != http.MethodPut {
		return false
	}
	app, tail, ok := strings.Cut(rest, "/")
	return ok && app != "" && tail == "container-files"
}

// isVolumeFileWrite bodies are bounded by volumes.file_max_upload_mb in the handler, after auth.
func isVolumeFileWrite(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/apps/")
	if !ok || r.Method != http.MethodPut {
		return false
	}
	parts := strings.Split(rest, "/")
	return len(parts) == 5 && parts[0] != "" && parts[1] == "volumes" && parts[2] != "" && parts[3] == "files" && parts[4] == "content"
}

// isAppBundleImport is bounded by apps.bundle_import_max_bytes in the handler, after auth.
func isAppBundleImport(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps/import-bundle"
}

// isPeerBackupUpload bodies are backup files, bounded by free disk after the peer's credential check.
func isPeerBackupUpload(r *http.Request) bool {
	return r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, peerbackup.Prefix)
}

// isGitPushUpload is the one route whose body (a pack) the handler bounds itself, after auth.
func isGitPushUpload(path string) bool {
	rest, ok := strings.CutPrefix(path, gitPushRoutePrefix)
	if !ok {
		return false
	}
	repo, tail, ok := strings.Cut(rest, "/")
	return ok && repo != "" && tail == gitReceivePackService
}

// isSourceUpload is the route whose archive body the handler bounds itself with APP_UPLOAD_MAX_BYTES, after auth.
func isSourceUpload(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/apps/")
	if !ok || r.Method != http.MethodPost {
		return false
	}
	app, tail, ok := strings.Cut(rest, "/")
	return ok && app != "" && tail == "uploads"
}

// isComposeUpload is bounded by the upload size setting in the handler, after auth.
func isComposeUpload(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/apps/")
	if !ok || r.Method != http.MethodPost {
		return false
	}
	app, tail, ok := strings.Cut(rest, "/")
	return ok && app != "" && tail == "compose/upload"
}

// isAssetObjectUpload streams to a temp file and is capped by assets.upload_max_bytes after auth, so the generic backstop must not apply.
func isAssetObjectUpload(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/assets/buckets/")
	if !ok || r.Method != http.MethodPut {
		return false
	}
	id, tail, ok := strings.Cut(rest, "/")
	return ok && id != "" && tail == "objects"
}

// isVolumeImport streams a volume archive that the handler bounds with volumes.transfer_max_bytes after auth.
func isVolumeImport(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/apps/")
	if !ok || r.Method != http.MethodPost {
		return false
	}
	parts := strings.Split(rest, "/")
	return len(parts) == 4 && parts[0] != "" && parts[1] == "volumes" && parts[2] != "" && parts[3] == "import"
}

// isSourceMapUpload is bounded by errors.sourcemap_max_bytes in the handler, after auth.
func isSourceMapUpload(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/apps/")
	if !ok || r.Method != http.MethodPut {
		return false
	}
	app, tail, ok := strings.Cut(rest, "/")
	return ok && app != "" && tail == "sourcemaps"
}

func isPreAuthPath(path, enginePrefix string) bool {
	switch {
	case strings.HasPrefix(path, "/api/v1/auth/"),
		strings.HasPrefix(path, "/api/v1/invites/accept"),
		strings.HasPrefix(path, "/api/v1/invites/preview"),
		strings.HasPrefix(path, "/api/v1/team-invites/accept"),
		path == peerPairPath:
		return true
	}
	return enginePrefix != "" && strings.HasPrefix(path, enginePrefix+"/")
}
