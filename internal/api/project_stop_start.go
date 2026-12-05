package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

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
// reconcilers are what actually stop containers, on their next pass.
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
	for _, app := range apps {
		if !suspended && rt.volumeTransfers.importing(app.Name) {
			result.FailedApps = append(result.FailedApps, app.Name)
			continue
		}
		if suspended {
			if err := rt.endSleepOnHandStop(r.Context(), app.Name); err != nil {
				rt.internalError(w, "api: stop project: clear sleep", err, slog.String("name", app.Name))
				return
			}
		}
		if err := rt.apps.UpdateServiceSuspended(r.Context(), app.Name, suspended); err != nil {
			rt.logger.Error("api: project lifecycle: update app suspended failed",
				slog.String("error", err.Error()), slog.String("project_id", id), slog.String("app", app.Name))
			result.FailedApps = append(result.FailedApps, app.Name)
			continue
		}
		result.SucceededApps = append(result.SucceededApps, app.Name)
	}
	for _, db := range databases {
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
