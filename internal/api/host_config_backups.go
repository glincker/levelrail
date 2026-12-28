package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/deviceconfig"
	"github.com/glincker/levelrail/internal/hostconfig"
)

// WithHostConfigBackups enables snapshots of this server's configuration files.
func WithHostConfigBackups(svc *hostconfig.Service) Option {
	// ref: 3441c5181e1a
	return func(rt *Router) { rt.hostConfig = svc }
}

type hostConfigSnapshotResource struct {
	ID        string `json:"id"`
	Files     int    `json:"files"`
	CreatedAt string `json:"created_at"`
}

type hostConfigFileResource struct {
	Path     string `json:"path"`
	Redacted bool   `json:"redacted"`
}

type hostConfigCaptureResult struct {
	Snapshot hostConfigSnapshotResource `json:"snapshot"`
	Changed  bool                       `json:"changed"`
}

type hostConfigPreview struct {
	Path     string              `json:"path"`
	Redacted bool                `json:"redacted"`
	Lines    []deviceconfig.Line `json:"lines"`
	// SafeLines is set for redacted files: snapshot lines that can be copied by hand.
	SafeLines []string `json:"safe_lines,omitempty"`
}

type hostConfigRestoreRequest struct {
	Path    string `json:"path"`
	Confirm string `json:"confirm"`
}

func (rt *Router) hostConfigReady(w http.ResponseWriter) bool {
	if rt.hostConfig == nil {
		writeError(w, http.StatusNotImplemented, "server config snapshots are not configured on this control plane (no master key set)")
		return false
	}
	return true
}

func (rt *Router) hostConfigError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, hostconfig.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found in the snapshots")
	case errors.Is(err, hostconfig.ErrContained):
		writeError(w, http.StatusConflict, "the control plane runs in a container and cannot see the server's files")
	default:
		rt.internalError(w, msg, err)
	}
}

func (rt *Router) handleListHostConfigSnapshots(w http.ResponseWriter, r *http.Request) {
	if !rt.hostConfigReady(w) {
		return
	}
	snaps, err := rt.hostConfig.Snapshots(r.Context())
	if err != nil {
		rt.hostConfigError(w, "api: list server config snapshots failed", err)
		return
	}
	out := make([]hostConfigSnapshotResource, 0, len(snaps))
	for _, s := range snaps {
		out = append(out, hostConfigSnapshotResource{ID: s.ID, Files: s.Files, CreatedAt: s.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCaptureHostConfig takes a server configuration snapshot.
func (rt *Router) handleCaptureHostConfig(w http.ResponseWriter, r *http.Request) {
	if !rt.hostConfigReady(w) {
		return
	}
	s, changed, err := rt.hostConfig.Capture(r.Context())
	if err != nil {
		rt.hostConfigError(w, "api: capture server config failed", err)
		return
	}
	writeJSON(w, http.StatusOK, hostConfigCaptureResult{
		Snapshot: hostConfigSnapshotResource{ID: s.ID, Files: s.Files, CreatedAt: s.CreatedAt}, Changed: changed,
	})
}

// handleListHostConfigFiles lists the files in a server configuration snapshot.
func (rt *Router) handleListHostConfigFiles(w http.ResponseWriter, r *http.Request) {
	if !rt.hostConfigReady(w) {
		return
	}
	files, err := rt.hostConfig.Files(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.hostConfigError(w, "api: read server config snapshot failed", err)
		return
	}
	out := make([]hostConfigFileResource, 0, len(files))
	for _, f := range files {
		out = append(out, hostConfigFileResource{Path: f.Path, Redacted: f.Redacted})
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePreviewHostConfigRestore shows what restoring one file would change.
func (rt *Router) handlePreviewHostConfigRestore(w http.ResponseWriter, r *http.Request) {
	if !rt.hostConfigReady(w) {
		return
	}
	live, f, err := rt.hostConfig.Compare(r.Context(), r.PathValue("id"), r.URL.Query().Get("path"))
	if err != nil {
		rt.hostConfigError(w, "api: compare server config file failed", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	out := hostConfigPreview{Path: f.Path, Redacted: f.Redacted, Lines: deviceconfig.Diff(live, f.Content)}
	if f.Redacted {
		out.SafeLines = hostconfig.SafeLines(out.Lines)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRestoreHostConfigFile writes one captured file back; the caller types its path to confirm.
func (rt *Router) handleRestoreHostConfigFile(w http.ResponseWriter, r *http.Request) {
	if !rt.hostConfigReady(w) {
		return
	}
	var req hostConfigRestoreRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Path == "" || req.Confirm != req.Path {
		writeError(w, http.StatusBadRequest, "confirm must repeat the path of the file to restore")
		return
	}
	id := r.PathValue("id")
	_, f, err := rt.hostConfig.Compare(r.Context(), id, req.Path)
	if err != nil {
		rt.hostConfigError(w, "api: restore server config: read failed", err)
		return
	}
	if f.Redacted {
		writeError(w, http.StatusConflict, "secret values were left out of this file, so it cannot be restored as is")
		return
	}
	if !rt.requireHubStepUp(w, r, hostStepUpID, true, "overwrites a configuration file of the server") {
		return
	}
	if err := rt.hostConfig.Restore(r.Context(), id, req.Path); err != nil {
		rt.hostConfigError(w, "api: restore server config file failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
