package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/adopt"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envExternalAppLogLines     = "APP_EXTERNAL_APP_LOG_LINES"
	envExternalAppLogMax       = "APP_EXTERNAL_APP_LOG_MAX_LINES"
	defaultExternalAppLogLines = 200
	defaultExternalAppLogMax   = 2000

	externalRunning = "running"
	externalPartial = "partial"
	externalStopped = "stopped"
	externalPaused  = "paused"
	externalMissing = "missing"
)

// ExternalAppStore keeps the records of stacks another tool runs. It never touches containers.
type ExternalAppStore interface {
	PutExternalApp(ctx context.Context, a store.ExternalApp) error
	GetExternalApp(ctx context.Context, name string) (store.ExternalApp, error)
	ListExternalApps(ctx context.Context) ([]store.ExternalApp, error)
	SetExternalAppProject(ctx context.Context, name, projectID string) error
	DeleteExternalApp(ctx context.Context, name string) error
}

type externalAppContainer struct {
	Name    string `json:"name"`
	Service string `json:"service,omitempty"`
	Image   string `json:"image"`
	// State is running, paused, stopped, or missing when a claimed container is gone.
	State  string                  `json:"state"`
	Health string                  `json:"health,omitempty"`
	Ports  []containerPortResource `json:"ports"`
	// Update is only sent for a single app, not in the list.
	Update *externalImageUpdate `json:"update,omitempty"`
}

type externalAppResource struct {
	Name           string `json:"name"`
	ComposeProject string `json:"compose_project,omitempty"`
	ProjectID      string `json:"project_id,omitempty"`
	// Status is running, partial, paused, stopped, or missing when no container is left.
	Status     string                 `json:"status"`
	Running    int                    `json:"running"`
	Containers []externalAppContainer `json:"containers"`
	ClaimedAt  string                 `json:"claimed_at"`
}

type externalAppProjectRequest struct {
	ProjectID string `json:"project_id"`
}

type externalAppRestartRequest struct {
	Confirm bool `json:"confirm"`
}

type externalAppLogsResponse struct {
	Container string `json:"container"`
	Logs      string `json:"logs"`
}

// externalAppLogTailer is the optional runtime capability to read recent container output.
type externalAppLogTailer interface {
	TailLogs(ctx context.Context, name string, lines int) (string, error)
}

func externalMatcher(a store.ExternalApp) docker.ExternalApp {
	return docker.ExternalApp{Project: a.ComposeProject, Container: a.ContainerName}
}

func externalMembers(a store.ExternalApp, all []docker.ContainerState) []docker.ContainerState {
	var out []docker.ContainerState
	for _, c := range all {
		if externalMatcher(a).Matches(c.Name, c.Labels) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func externalState(c docker.ContainerState) string {
	switch {
	case c.Paused:
		return externalPaused
	case c.Running:
		return externalRunning
	}
	return externalStopped
}

func toExternalApp(a store.ExternalApp, all []docker.ContainerState) externalAppResource {
	out := externalAppResource{
		Name: a.Name, ComposeProject: a.ComposeProject, ProjectID: a.ProjectID, ClaimedAt: a.CreatedAt,
		Status: externalMissing, Containers: []externalAppContainer{},
	}
	seen := map[string]bool{}
	paused := 0
	members := externalMembers(a, all)
	for _, c := range members {
		view := toContainerResource(c, false)
		state := externalState(c)
		switch state {
		case externalRunning:
			out.Running++
		case externalPaused:
			paused++
		}
		service := docker.ComposeService(c.Labels)
		seen[c.Name], seen["service:"+service] = true, true
		out.Containers = append(out.Containers, externalAppContainer{
			Name: c.Name, Service: service, Image: c.Image, State: state, Health: c.Health, Ports: view.Ports,
		})
	}
	switch {
	case len(members) == 0:
	case out.Running == len(members):
		out.Status = externalRunning
	case out.Running > 0:
		out.Status = externalPartial
	case paused > 0:
		out.Status = externalPaused
	default:
		out.Status = externalStopped
	}
	for _, c := range externalRecord(a).Containers {
		name := strings.TrimPrefix(c.Name, "/")
		// A recreated container can change its name but keeps its compose service.
		if seen[name] || (c.ComposeService != "" && seen["service:"+c.ComposeService]) {
			continue
		}
		out.Containers = append(out.Containers, externalAppContainer{
			Name: name, Service: c.ComposeService, Image: c.Image, State: externalMissing, Ports: []containerPortResource{},
		})
	}
	return out
}

func externalRecord(a store.ExternalApp) adopt.Record {
	var rec adopt.Record
	// An unreadable snapshot only loses the "missing" rows; live state does not need it.
	_ = json.Unmarshal([]byte(a.Record), &rec)
	return rec
}

func (rt *Router) externalAppCaller(w http.ResponseWriter, r *http.Request) bool {
	return rt.hostAdminCaller(w, r, "only an instance admin can use external apps on this server")
}

// externalHost lists every container on this server.
func (rt *Router) externalHost(w http.ResponseWriter, r *http.Request) (docker.Runtime, []docker.ContainerState, bool) {
	runtime, ok := rt.localDockerRuntime()
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "docker is not available on this control plane")
		return nil, nil, false
	}
	all, err := runtime.ListByPrefix(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: external apps: list containers failed", err)
		return nil, nil, false
	}
	return runtime, all, true
}

func (rt *Router) loadExternalApp(w http.ResponseWriter, r *http.Request) (store.ExternalApp, bool) {
	a, err := rt.externalApps.GetExternalApp(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writeExternalAppError(w, "api: load external app failed", err)
		return a, false
	}
	return a, true
}

func (rt *Router) writeExternalAppError(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, store.ErrExternalAppNotFound) {
		writeError(w, http.StatusNotFound, "external app not found")
		return
	}
	rt.internalError(w, msg, err)
}

// handleListExternalApps handles GET /api/v1/external-apps.
func (rt *Router) handleListExternalApps(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	apps, err := rt.externalApps.ListExternalApps(r.Context())
	if err != nil {
		rt.internalError(w, "api: list external apps failed", err)
		return
	}
	out := make([]externalAppResource, 0, len(apps))
	if len(apps) > 0 {
		_, all, ok := rt.externalHost(w, r)
		if !ok {
			return
		}
		for _, a := range apps {
			out = append(out, toExternalApp(a, all))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) writeExternalApp(w http.ResponseWriter, r *http.Request, a store.ExternalApp) {
	if _, all, ok := rt.externalHost(w, r); ok {
		writeJSON(w, http.StatusOK, toExternalApp(a, all))
	}
}

// handleGetExternalApp handles GET /api/v1/external-apps/{name}.
func (rt *Router) handleGetExternalApp(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	a, ok := rt.loadExternalApp(w, r)
	if !ok {
		return
	}
	runtime, all, ok := rt.externalHost(w, r)
	if !ok {
		return
	}
	out := toExternalApp(a, all)
	rt.addExternalUpdates(r.Context(), runtime, all, out.Containers)
	writeJSON(w, http.StatusOK, out)
}

// handleSetExternalAppProject handles PUT /api/v1/external-apps/{name}/project.
func (rt *Router) handleSetExternalAppProject(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	var req externalAppProjectRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "project not found"), projectRef(req.ProjectID)) {
		return
	}
	if req.ProjectID != "" {
		if _, err := rt.projects.GetProject(r.Context(), req.ProjectID); errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "project not found")
			return
		} else if err != nil {
			rt.internalError(w, "api: external app: load project failed", err)
			return
		}
	}
	if !rt.authorizeAgentDestination(w, r, req.ProjectID) {
		return
	}
	if err := rt.externalApps.SetExternalAppProject(r.Context(), r.PathValue("name"), req.ProjectID); err != nil {
		rt.writeExternalAppError(w, "api: set external app project failed", err)
		return
	}
	if a, ok := rt.loadExternalApp(w, r); ok {
		rt.writeExternalApp(w, r, a)
	}
}

// handleReleaseExternalApp handles DELETE /api/v1/external-apps/{name}. It forgets the record and never calls Docker.
func (rt *Router) handleReleaseExternalApp(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	if err := rt.externalApps.DeleteExternalApp(r.Context(), r.PathValue("name")); err != nil {
		rt.writeExternalAppError(w, "api: release external app failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// databasesFirst orders members so a stack finds its databases up; the reverse stops them last.
func databasesFirst(a store.ExternalApp, members []docker.ContainerState) []docker.ContainerState {
	db := map[string]bool{}
	for _, c := range externalRecord(a).Containers {
		if c.Kind == adopt.KindDatabase {
			db[strings.TrimPrefix(c.Name, "/")] = true
		}
	}
	out := slices.Clone(members)
	sort.SliceStable(out, func(i, j int) bool { return db[out[i].Name] && !db[out[j].Name] })
	return out
}

// readSelf is a variable so tests can place the control plane in a container.
var readSelf = docker.ReadSelf

// refuseOwnStack answers the request when stopping members would, or might, stop this process.
// Removing counts as stopping.
func (rt *Router) refuseOwnStack(w http.ResponseWriter, r *http.Request, members []docker.ContainerState) bool {
	self := readSelf()
	if self == (docker.Self{}) {
		return false
	}
	_, hosts, err := rt.adoptHostContainers(r.Context())
	if err != nil {
		rt.logger.Error("api: inspect containers before stop failed", slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether this stack runs the control plane, so nothing was changed")
		return true
	}
	own := adopt.FindOwn(hosts, self)
	for _, c := range members {
		if err := own[c.ID]; err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return true
		}
	}
	return false
}

type externalRun int

const (
	externalRunStart externalRun = iota
	externalRunStop
	externalRunRestart
)

// refuseAutoRemove answers the request when a stop would delete a container (docker run --rm)
// and its anonymous volumes. It fails closed when that cannot be read.
func (rt *Router) refuseAutoRemove(w http.ResponseWriter, r *http.Request, members []docker.ContainerState) bool {
	_, hosts, err := rt.adoptHostContainers(r.Context())
	if err != nil {
		rt.logger.Error("api: inspect containers before stop failed", slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether stopping would delete a container, so nothing was changed")
		return true
	}
	for _, c := range members {
		if !c.Running {
			continue
		}
		i := slices.IndexFunc(hosts, func(h docker.HostContainer) bool { return h.ID == c.ID })
		if i < 0 {
			writeError(w, http.StatusServiceUnavailable, "could not check whether stopping would delete "+c.Name+", so nothing was changed")
			return true
		}
		if hosts[i].AutoRemove {
			writeError(w, http.StatusConflict, c.Name+" is removed by Docker when it stops (--rm), with its anonymous volumes; nothing was changed")
			return true
		}
	}
	return false
}

func (rt *Router) handleRunExternalApp(w http.ResponseWriter, r *http.Request, run externalRun) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	a, ok := rt.loadExternalApp(w, r)
	if !ok {
		return
	}
	runtime, all, ok := rt.externalHost(w, r)
	if !ok {
		return
	}
	members := externalMembers(a, all)
	if len(members) == 0 {
		writeError(w, http.StatusConflict, "no container of this app is left on the server; create it again with the tool that runs it")
		return
	}
	if run != externalRunStart && rt.refuseOwnStack(w, r, members) {
		return
	}
	if run != externalRunStart && rt.refuseAutoRemove(w, r, members) {
		return
	}
	members = databasesFirst(a, members)
	if run == externalRunRestart {
		// Only what runs now comes back up, so a container stopped on purpose stays stopped.
		members = slices.DeleteFunc(members, func(c docker.ContainerState) bool { return !c.Running })
		if len(members) == 0 {
			writeError(w, http.StatusConflict, "nothing is running; start the app instead")
			return
		}
	}
	// Finish the whole stack even when the browser goes away, so it is never left half stopped.
	ctx := docker.WithExternalAccess(context.WithoutCancel(r.Context()))
	change := func(list []docker.ContainerState, start bool) (failed []string) {
		for _, c := range list {
			// A restart already stopped its members, whatever the listing said.
			if run != externalRunRestart && c.Running == start {
				continue
			}
			var err error
			if start {
				err = runtime.Start(ctx, c.ID)
			} else {
				err = runtime.Stop(ctx, c.ID, orphanedContainerStopTimeout)
			}
			if err != nil {
				rt.logger.Error("api: external app: container change failed", slog.String("app", a.Name), slog.String("container", c.Name), slog.String("error", err.Error()))
				failed = append(failed, c.Name)
			}
		}
		return failed
	}
	var failed []string
	verb := "started"
	if run != externalRunStart {
		reversed := slices.Clone(members)
		slices.Reverse(reversed)
		failed, verb = change(reversed, false), "stopped"
	}
	if run != externalRunStop {
		// Start even after a failed stop, so a restart does not leave the rest down.
		if f := change(members, true); len(f) > 0 {
			failed, verb = f, "started"
		}
	}
	if len(failed) > 0 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("these containers could not be %s: %s", verb, strings.Join(failed, ", ")))
		return
	}
	rt.writeExternalApp(w, r, a)
}

// handleStartExternalApp handles POST /api/v1/external-apps/{name}/start.
func (rt *Router) handleStartExternalApp(w http.ResponseWriter, r *http.Request) {
	rt.handleRunExternalApp(w, r, externalRunStart)
}

// handleStopExternalApp handles POST /api/v1/external-apps/{name}/stop.
func (rt *Router) handleStopExternalApp(w http.ResponseWriter, r *http.Request) {
	rt.handleRunExternalApp(w, r, externalRunStop)
}

// handleRestartExternalApp handles POST /api/v1/external-apps/{name}/restart.
func (rt *Router) handleRestartExternalApp(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	var req externalAppRestartRequest
	if r.ContentLength != 0 && !decodeReq(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "a restart interrupts the app; send confirm: true")
		return
	}
	rt.handleRunExternalApp(w, r, externalRunRestart)
}

// handleExternalAppLogs handles GET /api/v1/external-apps/{name}/logs. Only a container of the app can be read.
func (rt *Router) handleExternalAppLogs(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	lines := envInt(envExternalAppLogLines, defaultExternalAppLogLines)
	if raw := r.URL.Query().Get("lines"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "lines must be a positive number")
			return
		}
		lines = n
	}
	lines = min(lines, envInt(envExternalAppLogMax, defaultExternalAppLogMax))
	a, ok := rt.loadExternalApp(w, r)
	if !ok {
		return
	}
	runtime, all, ok := rt.externalHost(w, r)
	if !ok {
		return
	}
	tailer, can := runtime.(externalAppLogTailer)
	if !can {
		writeError(w, http.StatusNotImplemented, "container logs are not available on this control plane")
		return
	}
	want := r.URL.Query().Get("container")
	for _, c := range externalMembers(a, all) {
		if want != "" && c.Name != want {
			continue
		}
		out, err := tailer.TailLogs(r.Context(), c.ID, lines)
		if err != nil {
			rt.internalError(w, "api: external app logs failed", err, slog.String("container", c.Name))
			return
		}
		writeJSON(w, http.StatusOK, externalAppLogsResponse{Container: c.Name, Logs: secretmask.Mask(out)})
		return
	}
	writeError(w, http.StatusNotFound, "this app has no such container")
}

// externalAppOf names the external app a container belongs to, empty when none.
func externalAppOf(apps []store.ExternalApp, c docker.ContainerState) string {
	for _, a := range apps {
		if externalMatcher(a).Matches(c.Name, c.Labels) {
			return a.Name
		}
	}
	return ""
}
