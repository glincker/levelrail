package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type functionStarterRequest struct {
	// Starter is a runtime id (node, python, go), a starter id or the preset it belongs to.
	Starter string `json:"starter"`
}

type functionStarterResponse struct {
	Starter string `json:"starter"`
	// RequiredEnv names the variables the handler needs before it does useful work.
	RequiredEnv []string             `json:"required_env"`
	Upload      sourceUploadResource `json:"upload"`
}

// handleStageFunctionStarter handles POST /api/v1/functions/{name}/starter: it stores a built-in starter as an
// upload of the function, so the normal build trigger can deploy it by upload_hash without a git repository.
func (rt *Router) handleStageFunctionStarter(w http.ResponseWriter, r *http.Request) {
	// ref: 7c2536ad5297
	st := rt.uploadStore()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "source upload is not configured on this control plane")
		return
	}
	req, ok := decodeJSON[functionStarterRequest](w, r, maxPolicyBody)
	if !ok {
		return
	}
	// Only files compiled into the server are ever staged; the caller picks an id, never content or a path.
	files, required, ok := lookupStarterSource(req.Starter)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown starter, see GET /api/v1/functions/runtimes and GET /api/v1/functions/starters")
		return
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "function not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: function starter: load app failed", err, slog.String("name", name))
		return
	}
	sleep, err := rt.appSleep.GetAppSleep(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: function starter: load sleep settings failed", err, slog.String("name", name))
		return
	}
	// A starter replaces the running code, so an ordinary app is refused.
	if !sleep.HoldRequests || sleep.IdleMinutes <= 0 {
		writeError(w, http.StatusConflict, "this app is not a function: turn on sleep with request hold first")
		return
	}
	archive, err := packStarter(files)
	if err != nil {
		rt.internalError(w, "api: function starter: pack failed", err, slog.String("starter", req.Starter))
		return
	}
	rt.CleanupUploads(r.Context())
	limit := int64(rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyUploadMaxBytes))
	meta, deduped, err := st.Put(r.Context(), name, bytes.NewReader(archive), limit)
	if err != nil {
		rt.internalError(w, "api: function starter: store failed", err, slog.String("name", name))
		return
	}
	rt.logger.Info("api: function starter staged", slog.String("name", name), slog.String("hash", meta.Hash), slog.Bool("deduped", deduped))
	status := http.StatusCreated
	if deduped {
		status = http.StatusOK
	}
	writeJSON(w, status, functionStarterResponse{Starter: req.Starter, RequiredEnv: required, Upload: uploadResource(meta, deduped)})
}

func lookupStarterSource(id string) (files []functions.File, required []string, ok bool) {
	required = []string{}
	if rtm, found := functions.Lookup(id); found {
		return rtm.Files, required, true
	}
	for _, s := range functions.Starters() {
		if s.ID != id && s.Preset != id {
			continue
		}
		for _, e := range s.Env {
			if e.Required {
				required = append(required, e.Name)
			}
		}
		return s.Files, required, true
	}
	return nil, nil, false
}

// packStarter writes no timestamps, so the same starter always has the same upload hash.
func packStarter(files []functions.File) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: f.Path, Typeflag: tar.TypeReg, Size: int64(len(f.Content)), Mode: 0o644}); err != nil {
			return nil, fmt.Errorf("pack %s: %w", f.Path, err)
		}
		if _, err := tw.Write([]byte(f.Content)); err != nil {
			return nil, fmt.Errorf("pack %s: %w", f.Path, err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("close starter tar: %w", err)
	}
	if err := gz.Close(); err != nil {
		return nil, fmt.Errorf("close starter gzip: %w", err)
	}
	return buf.Bytes(), nil
}
