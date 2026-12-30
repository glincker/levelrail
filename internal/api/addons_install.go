package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Lifecycle audit actions for the add-on platform.
const (
	AuditActionAddonRefresh      = "addon.refresh"
	AuditActionAddonInstall      = "addon.install"
	AuditActionAddonRemove       = "addon.remove"
	AuditActionAddonRollback     = "addon.rollback"
	AuditActionAddonVerifyFailed = "addon.verify_failed"
	AuditActionAddonRevoked      = "addon.revoked"
)

type addonInstallRequest struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type addonAvailable struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Version          string `json:"version"`
	Publisher        string `json:"publisher"`
	Summary          string `json:"summary"`
	MinLevelrail     string `json:"min_levelrail"`
	PackSize         int64  `json:"pack_size"`
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installed_version,omitempty"`
	Revoked          bool   `json:"revoked"`
}

type addonIndexResponse struct {
	Loaded      bool             `json:"loaded"`
	Sequence    int64            `json:"sequence"`
	GeneratedAt string           `json:"generated_at"`
	Error       string           `json:"error,omitempty"`
	Addons      []addonAvailable `json:"addons"`
}

// addonClient returns the shared downloader, built on first use.
func (rt *Router) addonClient() *addons.Client {
	h := &rt.addonsState
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clientLocked(rt.dataDir, rt.DownloadMirror)
}

func addonLimits(cfg runtimesettings.AddonsLimits) addons.Limits {
	lim := addons.DefaultLimits()
	lim.MaxPackBytes = cfg.MaxPackBytes
	lim.IndexMaxAge = cfg.IndexMaxAge
	return lim
}

func (rt *Router) writeAddonError(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, addons.ErrUntrustedKey) || errors.Is(err, addons.ErrBadSignature) || errors.Is(err, addons.ErrHash) ||
		errors.Is(err, plugin.ErrIndexSignature) || errors.Is(err, plugin.ErrIndexReplay) || errors.Is(err, addons.ErrIdentity) {
		rt.auditImageRetention(r, AuditActionAddonVerifyFailed, "", map[string]any{"step": what})
	}
	switch {
	case errors.Is(err, addons.ErrNotListed), errors.Is(err, addons.ErrNotInstalled):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, addons.ErrNoIndex), errors.Is(err, addons.ErrInsecureURL), errors.Is(err, addons.ErrDowngrade):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, addons.ErrFetch):
		writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, addons.ErrStorage):
		rt.internalError(w, "addons "+what, err)
	case errors.Is(err, addons.ErrUntrustedKey), errors.Is(err, addons.ErrBadSignature), errors.Is(err, addons.ErrRevoked),
		errors.Is(err, addons.ErrIndexStale), errors.Is(err, addons.ErrHash), errors.Is(err, addons.ErrTooLarge),
		errors.Is(err, addons.ErrManifest), errors.Is(err, addons.ErrContent), errors.Is(err, addons.ErrUnsafePath),
		errors.Is(err, addons.ErrIdentity), errors.Is(err, addons.ErrUnknownKind),
		errors.Is(err, plugin.ErrIndexSignature), errors.Is(err, plugin.ErrIndexReplay), errors.Is(err, plugin.ErrIndexTooLarge), errors.Is(err, plugin.ErrIndexFormat):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		rt.internalError(w, "addons "+what, err)
	}
}

// handleAddonsIndex serves GET /api/v1/addons/index from the cached, re-verified index.
func (rt *Router) handleAddonsIndex(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	cfg := rt.runtimeSettings.ReadAddonsLimits(r.Context())
	out := addonIndexResponse{Addons: []addonAvailable{}}
	idx, err := rt.addonClient().Cached(addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots), addonLimits(cfg))
	if err != nil {
		if !errors.Is(err, addons.ErrNoIndex) {
			out.Error = err.Error()
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	installed, err := st.List()
	if err != nil {
		rt.internalError(w, "addons list", err)
		return
	}
	have := map[string]string{}
	for _, in := range installed {
		have[in.ID] = in.Version
	}
	out.Loaded, out.Sequence, out.GeneratedAt = true, idx.Sequence, idx.GeneratedAt
	for _, e := range idx.Addons {
		_, revoked := idx.IsRevoked(e.ID, e.Version, e.ManifestSHA256)
		cur, ok := have[e.ID]
		out.Addons = append(out.Addons, addonAvailable{
			ID: e.ID, Kind: e.Kind, Version: e.Version, Publisher: e.Publisher, Summary: e.Summary,
			MinLevelrail: e.MinLevelrail, PackSize: e.PackSize, Installed: ok && cur == e.Version, InstalledVersion: cur, Revoked: revoked,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAddonsRefresh serves POST /api/v1/addons/refresh and applies revocations to what is installed.
func (rt *Router) handleAddonsRefresh(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	cfg := rt.runtimeSettings.ReadAddonsLimits(r.Context())
	if cfg.IndexURL == "" {
		writeError(w, http.StatusBadRequest, "set addons.index_url first")
		return
	}
	idx, err := rt.addonClient().Refresh(r.Context(), cfg.IndexURL, addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots), addonLimits(cfg))
	if err != nil {
		rt.writeAddonError(w, r, "refresh", err)
		return
	}
	swept, err := st.Sweep(idx)
	if err != nil {
		rt.writeAddonError(w, r, "sweep", err)
		return
	}
	for _, sw := range swept {
		rt.auditImageRetention(r, AuditActionAddonRevoked, "", map[string]any{"id": sw.ID, "kind": sw.Kind, "removed": sw.Removed, "version": sw.Version})
	}
	rt.auditImageRetention(r, AuditActionAddonRefresh, "", map[string]any{"sequence": idx.Sequence, "addons": len(idx.Addons), "swept": len(swept)})
	writeJSON(w, http.StatusOK, map[string]any{"sequence": idx.Sequence, "generated_at": idx.GeneratedAt, "addons": len(idx.Addons), "swept": len(swept)})
}

// handleAddonsInstall serves POST /api/v1/addons/install for an entry of the cached index.
func (rt *Router) handleAddonsInstall(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	var req addonInstallRequest
	if err := decodeJSONBodyLimit(r, &req, pluginBodyLimit); err != nil || req.ID == "" || req.Version == "" {
		writeError(w, http.StatusBadRequest, "request body must be JSON with id and version")
		return
	}
	cfg := rt.runtimeSettings.ReadAddonsLimits(r.Context())
	lim := addonLimits(cfg)
	c := rt.addonClient()
	idx, err := c.Cached(addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots), lim)
	if err != nil {
		rt.writeAddonError(w, r, "install", err)
		return
	}
	in, err := c.Install(r.Context(), st, idx, req.ID, req.Version, lim)
	if err != nil {
		rt.writeAddonError(w, r, "install", err)
		return
	}
	rt.auditImageRetention(r, AuditActionAddonInstall, "", map[string]any{"id": in.ID, "kind": in.Kind, "version": in.Version, "manifest_sha256": in.ManifestSHA256})
	writeJSON(w, http.StatusCreated, in)
}

// handleAddonsRemove serves DELETE /api/v1/addons/{id}.
func (rt *Router) handleAddonsRemove(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	id := r.PathValue("id")
	list, err := st.List()
	if err != nil {
		rt.internalError(w, "addons list", err)
		return
	}
	for _, in := range list {
		if in.ID != id {
			continue
		}
		if err := st.Remove(in.Kind, in.ID); err != nil {
			rt.writeAddonError(w, r, "remove", err)
			return
		}
		rt.auditImageRetention(r, AuditActionAddonRemove, "", map[string]any{"id": in.ID, "kind": in.Kind, "version": in.Version})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, addons.ErrNotInstalled.Error())
}

// handleAddonsRollback serves POST /api/v1/addons/{id}/rollback to the previous kept version.
func (rt *Router) handleAddonsRollback(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	list, err := st.List()
	if err != nil {
		rt.internalError(w, "addons list", err)
		return
	}
	for _, in := range list {
		if in.ID != r.PathValue("id") {
			continue
		}
		back, err := st.Rollback(in.Kind, in.ID)
		if errors.Is(err, addons.ErrNoPrevious) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			rt.writeAddonError(w, r, "rollback", err)
			return
		}
		rt.auditImageRetention(r, AuditActionAddonRollback, "", map[string]any{"id": back.ID, "kind": back.Kind, "from": in.Version, "to": back.Version})
		writeJSON(w, http.StatusOK, back)
		return
	}
	writeError(w, http.StatusNotFound, addons.ErrNotInstalled.Error())
}
