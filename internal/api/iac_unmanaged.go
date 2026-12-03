package api

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

type unmanagedStore interface {
	stackOwnerLister
	ListApps(ctx context.Context) ([]store.App, error)
	ListEphemeralServiceNames(ctx context.Context) (map[string]bool, error)
}

type unmanagedApp struct {
	Name      string `json:"name"`
	App       string `json:"app,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
}

type unmanagedDatabase struct {
	Name      string `json:"name"`
	Engine    string `json:"engine"`
	ProjectID string `json:"project_id,omitempty"`
}

type unmanagedResponse struct {
	Apps      []unmanagedApp      `json:"apps"`
	Databases []unmanagedDatabase `json:"databases"`
}

// handleIaCUnmanaged lists apps and databases no stack owns. It never degrades:
// without ownership data every resource would look unmanaged.
func (rt *Router) handleIaCUnmanaged(w http.ResponseWriter, r *http.Request) {
	// ref: d86a466e795a
	if !experimental.Enabled(experimental.IaC) {
		writeJSON(w, http.StatusNotFound, experimentalError{Error: "the iac feature is off", Code: ExperimentalDisabledCode, Feature: string(experimental.IaC)})
		return
	}
	ledger, ok := rt.apps.(unmanagedStore)
	if !ok {
		rt.internalError(w, "api: unmanaged: store lacks stack ownership", errNoFilteredList)
		return
	}
	ctx := r.Context()
	owners, err := ledger.ListStackOwnerNames(ctx)
	if err != nil {
		rt.internalError(w, "api: unmanaged: stack owners", err)
		return
	}
	ephemeral, err := ledger.ListEphemeralServiceNames(ctx)
	if err != nil {
		rt.internalError(w, "api: unmanaged: previews", err)
		return
	}
	apps, err := ledger.ListApps(ctx)
	if err != nil {
		rt.internalError(w, "api: unmanaged: list apps", err)
		return
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: unmanaged: list services", err)
		return
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.internalError(w, "api: unmanaged: list databases", err)
		return
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: unmanaged: visibility", err)
		return
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: unmanaged: visibility", err)
		return
	}
	parents := make(map[string]string, len(apps))
	for _, a := range apps {
		parents[a.ID] = a.Name
	}
	owned := func(kind, name string) bool {
		return name != "" && stackOwners(owners).of(kind, kind+"/"+name) != ""
	}
	res := unmanagedResponse{Apps: []unmanagedApp{}, Databases: []unmanagedDatabase{}}
	for _, s := range services {
		parent := parents[s.AppID]
		// A compose app is owned as a whole, so members follow the parent.
		if owned("App", s.Name) || owned("App", parent) || ephemeral[s.Name] || !canSeeApp(s.Name) {
			continue
		}
		item := unmanagedApp{Name: s.Name, ProjectID: s.ProjectID}
		if parent != s.Name {
			item.App = parent
		}
		res.Apps = append(res.Apps, item)
	}
	for _, d := range databases {
		if owned("Database", d.Name) || !canSeeDB(d.Name) {
			continue
		}
		res.Databases = append(res.Databases, unmanagedDatabase{Name: d.Name, Engine: d.Engine, ProjectID: d.ProjectID})
	}
	writeJSON(w, http.StatusOK, res)
}
