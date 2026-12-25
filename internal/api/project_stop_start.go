package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// projectLifecycleResult is the response for POST /api/v1/projects/{id}/stop
// and .../start: which apps and databases in the project succeeded or
// failed the requested state change. Every resource is attempted
// independently, so one failure never aborts the rest, the same
// per-item-keep-going shape a bulk operation across many resources
// needs to report partial success honestly.
type projectLifecycleResult struct {
	SucceededApps      []string `json:"succeeded_apps"`
	SucceededDatabases []string `json:"succeeded_databases"`
	FailedApps         []string `json:"failed_apps,omitempty"`
	FailedDatabases    []string `json:"failed_databases,omitempty"`
	// ReleasedApps lists started apps whose saved changes went live without approval.
	ReleasedApps []string `json:"released_apps,omitempty"`
	// SkippedApps lists apps a stop left running or a start left stopped on purpose, with why.
	SkippedApps      []projectSkippedApp `json:"skipped_apps,omitempty"`
	SkippedDatabases []projectSkippedApp `json:"skipped_databases,omitempty"`
}

// projectLifecycleDenial is one resource that blocked a project stop or start.
// A resource the caller cannot see carries no name.
type projectLifecycleDenial struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name,omitempty"`
	Status  string            `json:"status"`
	Reasons []sleepBulkReason `json:"reasons"`
}

type projectLifecycleRefusal struct {
	apiError
	Denied []projectLifecycleDenial `json:"denied"`
}

// authorizeProjectLifecycle applies each resource's own stop or start route checks to it.
func (rt *Router) authorizeProjectLifecycle(r *http.Request, suspended bool, apps []store.DesiredService, databases []store.DesiredDatabase) ([]projectLifecycleDenial, error) {
	if len(apps)+len(databases) == 0 {
		return nil, nil
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	verb := "start"
	if suspended {
		verb = "stop"
	}
	var denied []projectLifecycleDenial
	check := func(kind, name, ability string) error {
		it := sleepBulkItem{Kind: kind, Name: name, Reasons: []sleepBulkReason{}}
		ok, err := rt.authorizeItemRoute(r.Context(), actor, ability, "POST /api/v1/"+kind+"s/{name}/"+verb, &it)
		if err != nil {
			return fmt.Errorf("%s %q: %w", kind, name, err)
		}
		if ok {
			return nil
		}
		d := projectLifecycleDenial{Kind: kind, Name: name, Status: it.Status, Reasons: it.Reasons}
		if it.Status == bulkNotFound {
			d.Name = ""
		}
		denied = append(denied, d)
		return nil
	}
	for _, app := range apps {
		if err := check(bulkKindApp, app.Name, AbilityDeploy); err != nil {
			return nil, err
		}
	}
	for _, db := range databases {
		if err := check(bulkKindDatabase, db.Name, AbilityWriteSensitive); err != nil {
			return nil, err
		}
	}
	return denied, nil
}

func projectLifecycleRefusalMessage(denied []projectLifecycleDenial, databases int) string {
	for _, d := range denied {
		if d.Kind == bulkKindDatabase {
			return fmt.Sprintf("this project has %d databases; stopping or starting them needs %s", databases, AbilityWriteSensitive)
		}
	}
	return "you are not allowed to stop or start every app in this project"
}

// handleStopProject handles POST /api/v1/projects/{id}/stop: suspends
// every app and database filed under the project, the project-scoped
// counterpart to handleStopApp/the future per-database stop route. Like
// those, this only sets Suspended; the application and database
// reconcilers are what actually stop containers, on their next pass. See
// restartGuard for the apps it skips.
func (rt *Router) handleStopProject(w http.ResponseWriter, r *http.Request) {
	rt.handleProjectLifecycle(w, r, true)
}

// handleStartProject handles POST /api/v1/projects/{id}/start: clears
// Suspended on every app and database filed under the project.
func (rt *Router) handleStartProject(w http.ResponseWriter, r *http.Request) {
	rt.handleProjectLifecycle(w, r, false)
}

func (rt *Router) handleProjectLifecycle(w http.ResponseWriter, r *http.Request, suspended bool) {
	id := r.PathValue("id")

	if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: project lifecycle: get project failed", err, slog.String("id", id))
		return
	}

	apps, err := rt.apps.ListDesiredServicesByProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: project lifecycle: list apps failed", err, slog.String("id", id))
		return
	}
	databases, err := rt.databases.ListDesiredDatabasesByProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: project lifecycle: list databases failed", err, slog.String("id", id))
		return
	}

	denied, err := rt.authorizeProjectLifecycle(r, suspended, apps, databases)
	if err != nil {
		rt.internalError(w, "api: project lifecycle: authorize", err, slog.String("id", id))
		return
	}
	if len(denied) > 0 {
		writeJSON(w, http.StatusForbidden, projectLifecycleRefusal{
			apiError: apiError{Error: projectLifecycleRefusalMessage(denied, len(databases)), Code: errorCodeForStatus(http.StatusForbidden), RequestID: w.Header().Get(requestIDHeader)},
			Denied:   denied,
		})
		return
	}

	result := projectLifecycleResult{
		SucceededApps:      []string{},
		SucceededDatabases: []string{},
	}
	var leftRunning []store.DesiredService
	for _, app := range apps {
		if !suspended {
			rt.startProjectApp(r, id, app.Name, &result)
			continue
		}
		reason, err := rt.restartGuard(r, app, disruptionStop)
		if err != nil {
			rt.logger.Error("api: project lifecycle: protection check failed", slog.String("error", err.Error()), slog.String("project_id", id), slog.String("app", app.Name))
			result.FailedApps = append(result.FailedApps, app.Name)
			leftRunning = append(leftRunning, app)
			continue
		}
		if reason != "" {
			result.SkippedApps = append(result.SkippedApps, projectSkippedApp{Name: app.Name, Reason: reason})
			leftRunning = append(leftRunning, app)
			continue
		}
		if err := rt.endSleepOnHandStop(r.Context(), app.Name); err != nil {
			rt.internalError(w, "api: stop project: clear sleep", err, slog.String("name", app.Name))
			return
		}
		if err := rt.apps.UpdateServiceSuspended(r.Context(), app.Name, true); err != nil {
			rt.logger.Error("api: project lifecycle: update app suspended failed",
				slog.String("error", err.Error()), slog.String("project_id", id), slog.String("app", app.Name))
			result.FailedApps = append(result.FailedApps, app.Name)
			leftRunning = append(leftRunning, app)
			continue
		}
		result.SucceededApps = append(result.SucceededApps, app.Name)
	}
	for _, db := range databases {
		if suspended {
			if reason := rt.databaseStopGuard(r.Context(), db.Name, leftRunning); reason != "" {
				result.SkippedDatabases = append(result.SkippedDatabases, projectSkippedApp{Name: db.Name, Reason: reason})
				continue
			}
		}
		if err := rt.setDatabaseSuspended(r.Context(), db.Name, suspended); err != nil {
			rt.logger.Error("api: project lifecycle: update database suspended failed",
				slog.String("error", err.Error()), slog.String("project_id", id), slog.String("database", db.Name))
			result.FailedDatabases = append(result.FailedDatabases, db.Name)
			continue
		}
		result.SucceededDatabases = append(result.SucceededDatabases, db.Name)
	}

	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, result)
}

// startProjectApp starts one app of a project start and files the outcome. It reads the app again under the
// save lock: the listed copy may miss a change saved since, which the start would release.
func (rt *Router) startProjectApp(r *http.Request, projectID, name string, result *projectLifecycleResult) {
	defer lockAppName(name)()
	fail := func(msg string, err error) {
		rt.logger.Error(msg, slog.String("error", err.Error()), slog.String("project_id", projectID), slog.String("app", name))
		result.FailedApps = append(result.FailedApps, name)
	}
	if rt.volumeTransfers.importing(name) {
		result.FailedApps = append(result.FailedApps, name)
		return
	}
	app, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		fail("api: project lifecycle: load app failed", err)
		return
	}
	refusal, releases, err := rt.startGate(r, *app)
	switch {
	case err != nil:
		fail("api: project lifecycle: approval check failed", err)
		return
	case !app.Suspended && (releases || refusal != ""):
		// Already up, and the write would clear the env latch that keeps the changes pending.
		result.SucceededApps = append(result.SucceededApps, name)
		return
	case refusal != "":
		result.SkippedApps = append(result.SkippedApps, projectSkippedApp{Name: name, Reason: refusal})
		return
	}
	if releases {
		if err := rt.detachReleasedCopy(r.Context(), name); err != nil {
			fail("api: project lifecycle: release saved changes failed", err)
			return
		}
	}
	if err := rt.apps.UpdateServiceSuspended(r.Context(), name, false); err != nil {
		fail("api: project lifecycle: update app suspended failed", err)
		return
	}
	result.SucceededApps = append(result.SucceededApps, name)
	if releases {
		rt.auditStartRelease(r, name)
		result.ReleasedApps = append(result.ReleasedApps, name)
	}
}

// databaseStopGuard says why a database must stay up for the apps left running.
// It refuses whenever their use of it cannot be ruled out.
func (rt *Router) databaseStopGuard(ctx context.Context, name string, leftRunning []store.DesiredService) string {
	if len(leftRunning) == 0 {
		return ""
	}
	const unchecked = "could not check which apps use it, and some apps were left running"
	svc, ok := rt.sleepBulkService(sleepActor{})
	if !ok {
		return unchecked
	}
	linked, unknown, err := svc.LinksAmong(ctx, name, leftRunning)
	switch {
	case err != nil:
		rt.logger.Error("api: stop project: database dependency check failed", slog.String("error", err.Error()), slog.String("database", name))
		return unchecked
	case len(linked) > 0:
		return "used by apps left running: " + strings.Join(linked, ", ")
	case len(unknown) > 0:
		return "could not confirm that apps left running do not use it: " + strings.Join(unknown, ", ")
	}
	return ""
}
