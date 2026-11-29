package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
)

// SetPipelineStepCache enables the step cache routes. nil is valid: the
// routes then return 501.
func (rt *Router) SetPipelineStepCache(c pipeline.StepCache) { rt.pipelineStepCache = c }

type pipelineStepCacheEntry struct {
	Family    string    `json:"family"`
	Key       string    `json:"key"`
	SizeBytes int64     `json:"size_bytes"`
	UpdatedAt time.Time `json:"updated_at"`
}

type pipelineStepCacheResponse struct {
	App        string                   `json:"app"`
	Entries    []pipelineStepCacheEntry `json:"entries"`
	TotalBytes int64                    `json:"total_bytes"`
}

type pipelineStepCacheClearResponse struct {
	App        string `json:"app"`
	Removed    int    `json:"removed"`
	FreedBytes int64  `json:"freed_bytes"`
}

// handleGetPipelineStepCache handles GET .../pipeline-cache.
func (rt *Router) handleGetPipelineStepCache(w http.ResponseWriter, r *http.Request) {
	if rt.pipelineStepCache == nil {
		writeError(w, http.StatusNotImplemented, "step cache is not configured")
		return
	}
	app := r.PathValue("name")
	entries, err := rt.pipelineStepCache.List(app)
	if err != nil {
		rt.internalError(w, "api: list step cache failed", err)
		return
	}
	out := pipelineStepCacheResponse{App: app, Entries: make([]pipelineStepCacheEntry, 0, len(entries))}
	for _, e := range entries {
		out.TotalBytes += e.SizeBytes
		out.Entries = append(out.Entries, pipelineStepCacheEntry{Family: e.Family, Key: e.Key, SizeBytes: e.SizeBytes, UpdatedAt: e.UpdatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleClearPipelineStepCache handles DELETE .../pipeline-cache. It only ever
// touches the app in the path.
func (rt *Router) handleClearPipelineStepCache(w http.ResponseWriter, r *http.Request) {
	if rt.pipelineStepCache == nil {
		writeError(w, http.StatusNotImplemented, "step cache is not configured")
		return
	}
	app := r.PathValue("name")
	n, freed, err := rt.pipelineStepCache.Clear(app)
	if err != nil {
		rt.internalError(w, "api: clear step cache failed", err)
		return
	}
	writeJSON(w, http.StatusOK, pipelineStepCacheClearResponse{App: app, Removed: n, FreedBytes: freed})
}
