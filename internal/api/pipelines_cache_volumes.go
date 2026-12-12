package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/pipeline"
)

// PipelineCacheVolumes is the job cache volume surface. *pipeline.Engine satisfies it.
type PipelineCacheVolumes interface {
	CacheVolumes(ctx context.Context) ([]pipeline.CacheVolume, error)
	PruneCacheVolumes(ctx context.Context, dryRun bool) (pipeline.CacheVolumePrune, error)
}

// SetPipelineCacheVolumes enables the cache volume routes. nil is valid: they return 501.
func (rt *Router) SetPipelineCacheVolumes(c PipelineCacheVolumes) { rt.pipelineCacheVolumes = c }

type pipelineCacheVolumesResponse struct {
	Volumes    []pipeline.CacheVolume `json:"volumes"`
	TotalBytes int64                  `json:"total_bytes"`
}

func (rt *Router) cacheVolumesError(w http.ResponseWriter, msg string, err error) {
	// ref: 3b3a2d9f628e
	if errors.Is(err, pipeline.ErrCacheVolumesUnsupported) {
		writeError(w, http.StatusNotImplemented, "this node cannot list job cache volumes")
		return
	}
	rt.internalError(w, msg, err)
}

// handleListPipelineCacheVolumes lists the job cache volumes of the control plane node.
//
// handleListPipelineCacheVolumes handles GET /api/v1/pipelines/cache-volumes.
func (rt *Router) handleListPipelineCacheVolumes(w http.ResponseWriter, r *http.Request) {
	if rt.pipelineCacheVolumes == nil {
		writeError(w, http.StatusNotImplemented, "pipelines are not configured")
		return
	}
	vols, err := rt.pipelineCacheVolumes.CacheVolumes(r.Context())
	if err != nil {
		rt.cacheVolumesError(w, "api: list cache volumes failed", err)
		return
	}
	out := pipelineCacheVolumesResponse{Volumes: vols}
	if out.Volumes == nil {
		out.Volumes = []pipeline.CacheVolume{}
	}
	for _, v := range vols {
		out.TotalBytes += max(v.SizeBytes, 0)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePrunePipelineCacheVolumes evicts old unused job cache volumes down to the cap.
//
// handlePrunePipelineCacheVolumes handles POST /api/v1/pipelines/cache-volumes/prune.
// A body without dry_run is a dry run, so nothing is removed by accident.
func (rt *Router) handlePrunePipelineCacheVolumes(w http.ResponseWriter, r *http.Request) {
	if rt.pipelineCacheVolumes == nil {
		writeError(w, http.StatusNotImplemented, "pipelines are not configured")
		return
	}
	body := struct {
		DryRun *bool `json:"dry_run"`
	}{}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	dry := body.DryRun == nil || *body.DryRun
	res, err := rt.pipelineCacheVolumes.PruneCacheVolumes(r.Context(), dry)
	if err != nil {
		rt.cacheVolumesError(w, "api: prune cache volumes failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
