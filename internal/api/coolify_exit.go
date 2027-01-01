package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/coolifyexit"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/telemetry"
)

func exitReportPlatform(p platformimport.Platform) bool {
	switch p {
	case platformimport.Coolify, platformimport.Dokploy, platformimport.CapRover, platformimport.Heroku, platformimport.Vercel, platformimport.DockerSSH:
		return true
	}
	return false
}

func (rt *Router) writeCoolifyExitReport(w http.ResponseWriter, r *http.Request, req platformImportRequest, disc *platformimport.Discovery) {
	opts, _, err := rt.importPlanOptions(r.Context(), req)
	if err != nil {
		rt.internalError(w, "api: coolify exit report: read targets failed", err)
		return
	}
	plan := platformimport.BuildPlan(disc, opts)
	report := coolifyexit.Build(disc, plan)
	report.Memory = coolifyexit.FitMemory(disc, plan, report.Mode, rt.hostAvailableMemory())
	writeJSON(w, http.StatusOK, report)
}

// hostAvailableMemory is the control plane host's available memory, 0 when unreadable.
func (rt *Router) hostAvailableMemory() int64 {
	read := rt.doctorHostMemory
	if read == nil {
		read = func() (int64, int64, error) { return telemetry.HostMemoryBytes() }
	}
	_, available, err := read()
	if err != nil {
		return 0
	}
	return available
}

// handleCoolifyExitReport handles POST /api/v1/migration/coolify/exit-report: it reads the
// source, creates nothing and stores nothing. Run again after staging it doubles as the
// verification report, because apps already imported show as imported.
func (rt *Router) handleCoolifyExitReport(w http.ResponseWriter, r *http.Request) {
	req, src, ok := rt.decodePlatformImport(w, r)
	if !ok {
		return
	}
	defer req.wipeSecrets()
	if !exitReportPlatform(platformimport.Platform(req.Platform)) {
		writeError(w, http.StatusBadRequest, "the exit report reads coolify, dokploy, caprover, heroku, vercel or docker-ssh")
		return
	}
	disc, err := src.Discover(r.Context())
	if err != nil {
		rt.writeImportError(w, err, req.Token)
		return
	}
	rt.writeCoolifyExitReport(w, r, req, disc)
}

// handleAppImportExitReport handles GET /api/v1/migration/apps/sessions/{id}/exit-report from
// the discovery a connected session holds in memory, so no source token is sent again.
func (rt *Router) handleAppImportExitReport(w http.ResponseWriter, r *http.Request) {
	sess, _, ok := rt.loadAppImport(w, r)
	if !ok {
		return
	}
	live := rt.appImportLive.get(sess.ID)
	if live == nil || live.disc == nil {
		writeError(w, http.StatusConflict, "the session is not connected to its source: reconnect it first")
		return
	}
	if !exitReportPlatform(live.disc.Platform) {
		writeError(w, http.StatusBadRequest, "the exit report reads coolify, dokploy, caprover, heroku, vercel or docker-ssh")
		return
	}
	rt.writeCoolifyExitReport(w, r, live.req, live.disc)
}
