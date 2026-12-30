package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type secretFileEnvSetter interface {
	SetServiceSecretFileEnv(ctx context.Context, name, key string, on bool) (bool, error)
}

type secretDeliveryRequest struct {
	File *bool `json:"file"`
}

type secretFilesResponse struct {
	// Keys are variable names only, never values.
	Keys     []string `json:"keys"`
	MountDir string   `json:"mount_dir"`
}

// handleListSecretFiles handles GET /api/v1/apps/{name}/secret-files.
func (rt *Router) handleListSecretFiles(w http.ResponseWriter, r *http.Request) {
	// ref: c8cd6cfe8217
	name := r.PathValue("name")
	if refuseReservedApp(w, name) {
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: list secret files: load app failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, secretFilesResponse{Keys: append([]string{}, svc.SecretFileEnv...), MountDir: docker.SecretFilesMountDir})
}

// secretFilesHostErr is why file delivery cannot work on this host, or nil.
func (rt *Router) secretFilesHostErr() error {
	if rt.secretFilesHost != nil {
		return rt.secretFilesHost()
	}
	return docker.CheckSecretFilesHost()
}

// secretFilesRefusal is why the reconciler would refuse to start this app with secret files, or "".
func (rt *Router) secretFilesRefusal(ctx context.Context, svc *store.DesiredService) string {
	if !rt.deviceSupported(svc) {
		return "file delivery of secrets works only for apps that run on this server, not on a remote node"
	}
	rep, ok := rt.dockerPinger.(daemonSecurityReporter)
	if !ok {
		return ""
	}
	sec, err := rep.DaemonSecurity(ctx)
	if err != nil {
		rt.logger.WarnContext(ctx, "api: secret delivery: read engine info", slog.String("error", err.Error()))
		return "the Docker engine could not be checked, try again when it answers"
	}
	if sec.Rootless || sec.UsernsRemap {
		return "file delivery of secrets is not supported on a rootless or user namespace remapped engine"
	}
	return ""
}

// handleSetSecretDelivery handles PUT /api/v1/apps/{name}/secrets/{key}/delivery.
// It chooses between env and file delivery for one secret variable.
func (rt *Router) handleSetSecretDelivery(w http.ResponseWriter, r *http.Request) {
	setter, ok := rt.apps.(secretFileEnvSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "file delivery of secrets is not supported by this store")
		return
	}
	name, key := r.PathValue("name"), r.PathValue("key")
	if !checkEnvKeys(w, []string{key}) || refuseReservedApp(w, name) {
		return
	}
	var req secretDeliveryRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.File == nil {
		writeError(w, http.StatusBadRequest, "file is required: true delivers the secret as a file, false as an environment variable")
		return
	}
	if *req.File && !docker.ValidSecretFileName(key) {
		writeError(w, http.StatusBadRequest, "this key cannot be used as a file name")
		return
	}
	if *req.File {
		// Turning it on here would only break the next restart, so refuse now.
		if err := rt.secretFilesHostErr(); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		svc, err := rt.apps.GetDesiredService(r.Context(), name)
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		if err != nil {
			rt.internalError(w, "api: set secret delivery: load app failed", err, slog.String("name", name))
			return
		}
		if why := rt.secretFilesRefusal(r.Context(), svc); why != "" {
			writeError(w, http.StatusConflict, why)
			return
		}
	}
	defer lockAppName(name)()
	changed, err := setter.SetServiceSecretFileEnv(r.Context(), name, key, *req.File)
	switch {
	case errors.Is(err, store.ErrServiceNotFound):
		writeError(w, http.StatusNotFound, "app not found")
		return
	case errors.Is(err, store.ErrNotSecretEnv):
		writeError(w, http.StatusConflict, "this key is not a secret variable of the app, set it as a secret first")
		return
	case err != nil:
		rt.internalError(w, "api: set secret delivery failed", err, slog.String("name", name), slog.String("key", key))
		return
	}
	if changed {
		title := "Secret delivered as a file: " + key
		if !*req.File {
			title = "Secret delivered as an environment variable: " + key
		}
		rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: []string{key}, Title: title})
		rt.nudgeReconciler()
	}
	w.WriteHeader(http.StatusNoContent)
}
