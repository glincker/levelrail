package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/adopt"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAdoptCopyTimeout     = "APP_ADOPT_COPY_TIMEOUT"
	defaultAdoptCopyTimeout = 2 * time.Hour

	adoptCopied  = "copied"
	adoptMissing = "missing"
	adoptFailed  = "failed"
)

type adoptFolderApplyRequest struct {
	Path    string `json:"path"`
	Project string `json:"project"`
	Name    string `json:"name,omitempty"`
	Confirm bool   `json:"confirm"`
}

type adoptFolderCopy struct {
	Source string `json:"source"`
	Dest   string `json:"dest"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type adoptFolderApplyResponse struct {
	App      string            `json:"app"`
	Services []string          `json:"services"`
	Volumes  []adoptFolderCopy `json:"volumes"`
	Warnings []adopt.Note      `json:"warnings"`
}

type volumeGuard interface {
	volumeChecker
	VolumeOwnedByPlatform(ctx context.Context, name string) (bool, error)
}

type volumeChecker interface {
	VolumeExists(ctx context.Context, name string) (bool, error)
}

// adoptFolderCaller refuses everyone but an instance admin: the folder is the host's own disk.
func (rt *Router) adoptFolderCaller(w http.ResponseWriter, r *http.Request) bool {
	// ref: 0f05fd82dced
	return rt.hostAdminCaller(w, r, "only an instance admin can read folders on this server")
}

// hostAdminCaller refuses agents and everyone but an instance admin, with denied as the reason.
func (rt *Router) hostAdminCaller(w http.ResponseWriter, r *http.Request, denied string) bool {
	if _, restricted := rt.restrictedAgent(r); restricted || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, msgAgentNoHostRead)
		return false
	}
	if !callerIsInstance(r) {
		writeError(w, http.StatusForbidden, denied)
		return false
	}
	return true
}

func (rt *Router) adoptHostContainers(ctx context.Context) (docker.Runtime, []docker.HostContainer, error) {
	runtime, ok := rt.localDockerRuntime()
	inspector, can := runtime.(docker.HostContainerInspector)
	if !ok || !can {
		return nil, nil, errors.New("docker is not available on this control plane")
	}
	hosts, err := inspector.InspectHostContainers(ctx, adoptEnvSecret)
	return runtime, hosts, err
}

// adoptStillRunning reports whether the original stack still has a running container.
func adoptStillRunning(p adopt.FolderProject, hosts []docker.HostContainer) bool {
	for _, c := range hosts {
		if c.State == "running" && (c.ComposeWorkingDir == p.Path || c.ComposeProject == p.Name) {
			return true
		}
	}
	return false
}

// handleAdoptFolderScan lists the compose projects in a folder on this server. It only reads.
func (rt *Router) handleAdoptFolderScan(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptFolderCaller(w, r) {
		return
	}
	scan, err := adopt.ScanFolder(r.URL.Query().Get("path"), adopt.FolderLimitsFromEnv())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), envDuration(envAdoptTimeout, defaultAdoptTimeout))
	defer cancel()
	// Running and missing-volume marks are advisory here; apply checks again.
	runtime, hosts, err := rt.adoptHostContainers(ctx)
	if err != nil {
		rt.logger.Warn("api: adopt folders: host inspection failed", slog.String("error", err.Error()))
	}
	checker, _ := runtime.(volumeChecker)
	for i := range scan.Projects {
		p := &scan.Projects[i]
		p.Running = adoptStillRunning(*p, hosts)
		for j := range p.Volumes {
			v := &p.Volumes[j]
			if checker == nil || v.Kind != adopt.VolumeCopy {
				continue
			}
			if exists, err := checker.VolumeExists(ctx, v.Source); err == nil {
				v.Missing = !exists
			}
		}
	}
	writeJSON(w, http.StatusOK, scan)
}

// handleAdoptFolderApply saves one project as a stopped app and copies its named
// volumes. The source folder and volumes are only read.
func (rt *Router) handleAdoptFolderApply(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptFolderCaller(w, r) {
		return
	}
	req, ok := decodeJSON[adoptFolderApplyRequest](w, r, 1<<16)
	if !ok {
		return
	}
	prepared, err := adopt.PrepareFolderProject(req.Path, req.Project, req.Name, adopt.FolderLimitsFromEnv())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	report := prepared.Report
	if len(report.Blockers) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "this project cannot be moved in: "+report.Blockers[0].Subject+": "+report.Blockers[0].Message)
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm is required: review what will not carry over first")
		return
	}
	runtime, hosts, err := rt.adoptHostContainers(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "cannot check whether the original stack is stopped")
		return
	}
	if adoptStillRunning(report, hosts) {
		writeError(w, http.StatusConflict, "the original stack is still running; stop it with docker compose stop (do not remove its volumes), then retry")
		return
	}

	mu := composeGitLock(report.AppName)
	mu.Lock()
	defer mu.Unlock()
	if !rt.adoptNameFree(w, r, report) || !rt.adoptVolumesSafe(w, r, runtime, report) {
		return
	}
	deployed, ok := rt.deployComposeBody(w, r, report.AppName, prepared.Body, composeDeployOpts{
		source:    store.ComposeRevisionSourceAPI,
		interpEnv: prepared.InterpEnv,
		suspended: true,
	})
	if !ok {
		return
	}
	resp := adoptFolderApplyResponse{App: report.AppName, Services: []string{}, Volumes: []adoptFolderCopy{}, Warnings: report.Warnings}
	for _, s := range deployed.Services {
		resp.Services = append(resp.Services, s.Name)
	}
	// A dropped client must not leave a volume half copied.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), envDuration(envAdoptCopyTimeout, defaultAdoptCopyTimeout))
	defer cancel()
	for _, v := range report.Volumes {
		if v.Kind == adopt.VolumeCopy {
			resp.Volumes = append(resp.Volumes, rt.adoptCopyVolume(ctx, runtime, report.AppName, v))
		}
	}
	writeJSON(w, http.StatusCreated, resp)
}

// adoptNameFree refuses to write over an app that already exists.
func (rt *Router) adoptNameFree(w http.ResponseWriter, r *http.Request, p adopt.FolderProject) bool {
	existing, err := rt.appGroups.ListServicesByApp(r.Context(), p.AppName)
	if err != nil {
		rt.internalError(w, "api: adopt folder: list services failed", err)
		return false
	}
	taken := len(existing) > 0
	names := []string{p.AppName}
	for _, s := range p.Services {
		names = append(names, p.AppName+"-"+s.Name)
	}
	for _, name := range names {
		_, err := rt.apps.GetDesiredService(r.Context(), name)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: adopt folder: read service failed", err)
			return false
		}
		taken = taken || err == nil
	}
	if taken {
		writeError(w, http.StatusConflict, "an app with this name already exists; choose another name")
		return false
	}
	return true
}

// adoptVolumesSafe refuses another app's volume as a source, and any destination
// that already exists: copying would merge old and new data. It fails closed.
func (rt *Router) adoptVolumesSafe(w http.ResponseWriter, r *http.Request, runtime docker.Runtime, p adopt.FolderProject) bool {
	checker, ok := runtime.(volumeGuard)
	for _, v := range p.Volumes {
		if v.Kind != adopt.VolumeCopy {
			continue
		}
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "volumes cannot be checked on this server")
			return false
		}
		owned, err := checker.VolumeOwnedByPlatform(r.Context(), v.Source)
		var exists bool
		if err == nil {
			exists, err = checker.VolumeExists(r.Context(), v.Dest)
		}
		switch {
		case err != nil:
			rt.internalError(w, "api: adopt folder: check volume failed", err, slog.String("volume", v.Source))
			return false
		case owned:
			writeError(w, http.StatusConflict, "the volume "+v.Source+" belongs to an app on this server and cannot be copied")
			return false
		case exists:
			writeError(w, http.StatusConflict, "the volume "+v.Dest+" already exists, probably from a deleted app; remove it or choose another name")
			return false
		}
	}
	return true
}

func (rt *Router) adoptCopyVolume(ctx context.Context, runtime docker.Runtime, app string, v adopt.FolderVolume) adoptFolderCopy {
	out := adoptFolderCopy{Source: v.Source, Dest: v.Dest, Status: adoptFailed}
	checker, ok := runtime.(volumeChecker)
	if !ok {
		out.Error = "volumes cannot be checked on this server"
		return out
	}
	exists, err := checker.VolumeExists(ctx, v.Source)
	if err == nil && !exists {
		out.Status = adoptMissing
		return out
	}
	if err == nil {
		err = docker.EnsureVolumeFor(ctx, runtime, v.Dest, docker.VolumeOwner{App: app + "-" + v.Service, Name: v.Dest})
	}
	if err == nil {
		err = backup.CopyVolume(ctx, runtime, v.Source, v.Dest)
	}
	if err != nil {
		rt.logger.Warn("api: adopt folder: copy volume failed", slog.String("volume", v.Source), slog.String("error", err.Error()))
		out.Error = "copy failed, see the server log"
		return out
	}
	out.Status = adoptCopied
	return out
}
