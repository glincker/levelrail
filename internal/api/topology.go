package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// handleGetProjectTopology handles GET /api/v1/projects/{id}/topology: a
// diagram-ready graph of how this project's apps, databases, and shared
// volumes actually relate, derived from already-stored desired state
// (see buildTopologyGraph's own doc comment for exactly which field
// backs each edge kind). AbilityRead, the same ordinary boundary
// GET /api/v1/projects/{id} itself uses, not AbilityRoot: reading the
// topology has no fleet-level consequence.
func (rt *Router) handleGetProjectTopology(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	format, ok := topologyFormat(w, r)
	if !ok {
		return
	}

	if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get project topology: load project failed", err, slog.String("id", id))
		return
	}

	services, err := rt.apps.ListDesiredServicesByProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: get project topology: list services failed", err, slog.String("id", id))
		return
	}
	databases, err := rt.databases.ListDesiredDatabasesByProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: get project topology: list databases failed", err, slog.String("id", id))
		return
	}

	rt.respondTopology(w, r, id, services, databases, format)
}

// handleGetTopology handles GET /api/v1/topology: the same graph across the
// whole install.
func (rt *Router) handleGetTopology(w http.ResponseWriter, r *http.Request) {
	format, ok := topologyFormat(w, r)
	if !ok {
		return
	}
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: get topology: list services failed", err)
		return
	}
	databases, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		rt.internalError(w, "api: get topology: list databases failed", err)
		return
	}
	rt.respondTopology(w, r, "", services, databases, format)
}

// respondTopology builds the graph from only the resources the caller can
// read, so no node or edge names anything else.
func (rt *Router) respondTopology(w http.ResponseWriter, r *http.Request, projectID string, allServices []store.DesiredService, allDatabases []store.DesiredDatabase, format string) {
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: get topology: visibility", err)
		return
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: get topology: visibility", err)
		return
	}
	services := make([]store.DesiredService, 0, len(allServices))
	for _, s := range allServices {
		if canSeeApp(s.Name) {
			services = append(services, s)
		}
	}
	databases := make([]store.DesiredDatabase, 0, len(allDatabases))
	for _, d := range allDatabases {
		if canSeeDB(d.Name) {
			databases = append(databases, d)
		}
	}

	appControllers := make([]string, len(services))
	for i, s := range services {
		appControllers[i] = applicationControllerName(s.Name)
	}
	dbControllers := make([]string, len(databases))
	for i, d := range databases {
		dbControllers[i] = databaseControllerName(d.Name)
	}
	allControllers := append(append([]string{}, appControllers...), dbControllers...)

	conditionsByController, err := rt.deploys.GetConditionsForControllers(r.Context(), allControllers)
	if err != nil {
		rt.internalError(w, "api: get topology: batch load conditions failed", err, slog.String("path", r.URL.Path))
		return
	}

	sleeping, err := rt.sleepingApps(r.Context())
	if err != nil {
		rt.internalError(w, "api: get topology: list sleeping apps failed", err, slog.String("path", r.URL.Path))
		return
	}
	appStatus := make(map[string]appStatusSummary, len(services))
	for _, s := range services {
		appStatus[s.Name] = withSleepStatus(summarizeAppConditions(conditionsByController[applicationControllerName(s.Name)]), sleeping[s.Name])
	}
	dbStatus := make(map[string]appStatusSummary, len(databases))
	for _, d := range databases {
		dbStatus[d.Name] = summarizeAppConditions(conditionsByController[databaseControllerName(d.Name)])
	}

	graph := buildTopologyGraph(services, databases, appStatus, dbStatus)
	applyAppDeployFacts(&graph, services, rt.topologyDeploys(r, services))

	lbServices := make(map[string]bool)
	if rt.lb.store != nil {
		rows, err := rt.lb.store.ListLoadBalancerRows(r.Context())
		if err != nil {
			rt.internalError(w, "api: get topology: list load balancers failed", err, slog.String("path", r.URL.Path))
			return
		}
		for _, row := range rows {
			lbServices[row.Service] = true
		}
	}
	nodesByID := make(map[string]store.Node)
	if rt.nodes != nil {
		nodes, err := rt.nodes.ListNodes(r.Context())
		if err != nil {
			rt.internalError(w, "api: get topology: list nodes failed", err, slog.String("path", r.URL.Path))
			return
		}
		for _, n := range nodes {
			nodesByID[n.ID] = n
		}
	}
	addInfraNodes(&graph, services, databases, lbServices, nodesByID, rt.localNodeID)
	tasks, pipes, lastRun := rt.topologyJobSources(r, graph)
	addJobNodes(&graph, tasks, pipes, lastRun, topologyJobScope{ProjectID: projectID, Global: projectID == "", Sees: rt.topologyPipelineSees(r)}, time.Now(), topologyJobNodeMax())
	certs, dnsCounts := rt.topologyFactSources(r, graph)
	applyTopologyFacts(&graph, certs, dnsCounts)
	rt.addBoundaryNodes(r, &graph, services, rt.callerHasAbility(r, AbilityRoot))

	writeTopology(w, graph, format)
}

// topologyPipelineSees resolves the caller once and caches each owner check,
// failing closed on any error.
func (rt *Router) topologyPipelineSees(r *http.Request) func(scope, projectID string) bool {
	var v scheduleViewer
	var resolved, ok bool
	cache := map[string]bool{}
	return func(scope, projectID string) bool {
		if !resolved {
			resolved = true
			pt, pid, _, err := rt.callerPrincipal(r)
			if err != nil {
				return false
			}
			abilities, policies, sc, err := rt.callerScope(r)
			if err != nil {
				return false
			}
			v, ok = scheduleViewer{pt, pid, abilities, policies, sc.teams, nil}, true
		}
		if !ok {
			return false
		}
		key := scope + "|" + projectID
		if c, hit := cache[key]; hit {
			return c
		}
		allowed, err := rt.seesPipelineOwner(r.Context(), v, scope, projectID)
		cache[key] = err == nil && allowed
		return cache[key]
	}
}
