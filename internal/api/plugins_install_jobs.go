package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// installJobLimits reads the live job table limits from runtime settings.
func (rt *Router) installJobLimits() plugin.JobLimits {
	// ref: 62bfb7196f3a
	ctx := context.Background()
	return plugin.JobLimits{
		Retention:     time.Duration(rt.tunableInt(ctx, runtimesettings.KeyPluginInstallJobRetentionMinutes, "APP_PLUGIN_INSTALL_JOB_RETENTION_MINUTES", 60)) * time.Minute,
		MaxConcurrent: rt.tunableInt(ctx, runtimesettings.KeyPluginInstallMaxConcurrent, "APP_PLUGIN_INSTALL_MAX_CONCURRENT", 2),
		ListLimit:     rt.tunableInt(ctx, runtimesettings.KeyPluginInstallJobListLimit, "APP_PLUGIN_INSTALL_JOB_LIST_LIMIT", 20),
		ImagePull:     time.Duration(rt.tunableInt(ctx, runtimesettings.KeyPluginInstallPullMinutes, "APP_PLUGIN_INSTALL_PULL_MINUTES", 10)) * time.Minute,
	}
}

func (rt *Router) orphanMinAge() time.Duration {
	h := rt.tunableInt(context.Background(), runtimesettings.KeyPluginOrphanAgeHours, "APP_PLUGIN_ORPHAN_MIN_AGE_HOURS", 24)
	return time.Duration(h) * time.Hour
}

func (rt *Router) writeInstallJobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, plugin.ErrInstallInProgress):
		writeCodedError(w, http.StatusConflict, "install_in_progress", err.Error())
	case errors.Is(err, plugin.ErrTooManyInstalls):
		writeCodedError(w, http.StatusTooManyRequests, "too_many_installs", err.Error())
	case errors.Is(err, plugin.ErrJobNotFound):
		writeError(w, http.StatusNotFound, "install job not found")
	case errors.Is(err, plugin.ErrHasRecord):
		writeError(w, http.StatusConflict, err.Error())
	default:
		rt.writeMarketplaceError(w, "install job", err)
	}
}

type installJobStarted struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// handleStartInstallJob serves POST /api/v1/plugins/install-jobs. It returns at once; poll the job for progress.
func (rt *Router) handleStartInstallJob(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.marketplaceService(w)
	if !ok {
		return
	}
	var req plugin.InstallJobRequest
	if err := decodeJSONBodyLimit(r, &req, pluginBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON")
		return
	}
	job, err := m.Jobs().Start(req, rt.pluginActor(r))
	if err != nil {
		rt.writeInstallJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, installJobStarted{ID: job.ID, State: job.State})
}

// handleGetInstallJob serves GET /api/v1/plugins/install-jobs/{id}.
func (rt *Router) handleGetInstallJob(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.marketplaceService(w)
	if !ok {
		return
	}
	job, err := m.Jobs().Get(r.PathValue("id"))
	if err != nil {
		rt.writeInstallJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// handleListInstallJobs serves GET /api/v1/plugins/install-jobs, newest first.
func (rt *Router) handleListInstallJobs(w http.ResponseWriter, _ *http.Request) {
	m, ok := rt.marketplaceService(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Jobs []plugin.InstallJob `json:"jobs"`
	}{m.Jobs().List(0)})
}

// handleCleanPluginOrphans serves DELETE /api/v1/plugins/{name}/orphans: leftovers of a plugin id that has no installed record.
func (rt *Router) handleCleanPluginOrphans(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.pluginManager(w)
	if !ok {
		return
	}
	removed, err := m.RemoveOrphans(r.Context(), r.PathValue("name"), rt.pluginActor(r))
	if err != nil {
		var inv *plugin.InvalidError
		if errors.As(err, &inv) {
			writeError(w, http.StatusBadRequest, inv.Error())
			return
		}
		rt.writeInstallJobError(w, err)
		return
	}
	if removed == nil {
		removed = []string{}
	}
	writeJSON(w, http.StatusOK, struct {
		Removed []string `json:"removed"`
	}{removed})
}
