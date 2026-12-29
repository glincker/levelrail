package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"

	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/store"
)

type databaseLink struct {
	App    string `json:"app"`
	EnvVar string `json:"env_var"`
	Field  string `json:"field"`
	// Kind says how the app stores the link: "connection" or the older single "attachment".
	Kind string `json:"kind"`
}

const (
	databaseLinkConnection = "connection"
	databaseLinkAttachment = "attachment"
)

type connectDatabaseRequest struct {
	App    string `json:"app"`
	EnvVar string `json:"env_var"`
	Field  string `json:"field"`
	// Replaces names the database the variable must still point at. The link is
	// then moved in place, or refused with 409 when it changed meanwhile.
	Replaces string `json:"replaces,omitempty"`
}

// handleListDatabaseLinks handles GET /api/v1/databases/{name}/links: every
// app env var that resolves from this database (connections and the legacy
// single attachment), limited to apps the caller may read.
func (rt *Router) handleListDatabaseLinks(w http.ResponseWriter, r *http.Request) {
	dbName := r.PathValue("name")
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: list database links failed", err)
		return
	}
	links := make([]databaseLink, 0)
	for i := range services {
		var found []databaseLink
		for envVar, ref := range services[i].DatabaseEnv {
			if ref.Database == dbName {
				found = append(found, databaseLink{App: services[i].Name, EnvVar: envVar, Field: ref.Field, Kind: databaseLinkConnection})
			}
		}
		if att := services[i].DatabaseAttachment; att != nil && att.DatabaseName == dbName {
			found = append(found, databaseLink{App: services[i].Name, EnvVar: att.EnvVar, Field: att.Field, Kind: databaseLinkAttachment})
		}
		if len(found) == 0 {
			continue
		}
		denied, err := rt.firstDeniedRef(r, AbilityRead, appRefs([]string{services[i].Name}))
		if err != nil {
			rt.internalError(w, "api: list database links authz failed", err)
			return
		}
		if denied == nil {
			links = append(links, found...)
		}
	}
	sort.Slice(links, func(a, b int) bool {
		if links[a].App != links[b].App {
			return links[a].App < links[b].App
		}
		return links[a].EnvVar < links[b].EnvVar
	})
	writeJSON(w, http.StatusOK, map[string][]databaseLink{"links": links})
}

// handleConnectDatabaseApp handles POST /api/v1/databases/{name}/links: the
// database-side one-click form of POST /api/v1/apps/{app}/connections.
func (rt *Router) handleConnectDatabaseApp(w http.ResponseWriter, r *http.Request) {
	var req connectDatabaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || req.App == "" {
		writeError(w, http.StatusBadRequest, "app is required")
		return
	}
	denied, err := rt.firstDeniedRef(r, AbilityWrite, appRefs([]string{req.App}))
	if err != nil {
		rt.internalError(w, "api: connect database authz failed", err)
		return
	}
	if denied != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if !rt.authorizeAgentTargets(w, r, refKindApp, AbilityWrite, req.App) {
		return
	}
	if mayLink, err := rt.agentMayActOnApps(r, AbilityWrite, "POST /api/v1/apps/{name}/connections", req.App); err != nil {
		rt.internalError(w, "api: connect database agent gate failed", err)
		return
	} else if !mayLink {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if req.Replaces != "" {
		rt.replaceDatabaseLink(w, r, req)
		return
	}
	rt.createAppConnection(w, r, req.App, createAppConnectionRequest{Database: r.PathValue("name"), Field: req.Field, EnvVar: req.EnvVar})
}

// replaceDatabaseLink points one existing link at another database of the same
// engine. It only writes when the link still is what the caller was shown.
func (rt *Router) replaceDatabaseLink(w http.ResponseWriter, r *http.Request, req connectDatabaseRequest) {
	ctx, to := r.Context(), r.PathValue("name")
	if req.EnvVar == "" || req.Field == "" {
		writeError(w, http.StatusBadRequest, "env_var and field are required with replaces")
		return
	}
	if req.Replaces == to {
		writeError(w, http.StatusBadRequest, "replaces must name another database")
		return
	}
	if !rt.authorizeDatabaseRefs(w, r, req.App, req.Replaces, to) {
		return
	}
	// Moving a link away changes who uses that database, so reading it is not enough.
	denied, err := rt.firstDeniedRef(r, AbilityWrite, databaseRefs([]string{req.Replaces, to}))
	if err != nil {
		rt.internalError(w, "api: replace database link authz failed", err)
		return
	}
	if denied != nil {
		writeError(w, http.StatusForbidden, "moving a link needs write access to both databases")
		return
	}
	dbs := map[string]*store.DesiredDatabase{}
	external := false
	for _, name := range []string{req.Replaces, to} {
		d, ext, err := rt.lookupAppDatabase(ctx, name)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			writeError(w, http.StatusBadRequest, "unknown database")
			return
		} else if err != nil {
			rt.internalError(w, "api: replace database link: look up database failed", err, slog.String("database", name))
			return
		}
		dbs[name], external = d, ext
	}
	target := dbs[to]
	if from := dbs[req.Replaces]; from.Engine != target.Engine {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cannot move a link from %s to %s: the engines differ", from.Engine, target.Engine))
		return
	}
	if !databaseFieldSupported(external, target.Engine, req.Field) {
		writeError(w, http.StatusBadRequest, "field \""+req.Field+"\" is not supported for "+target.Engine+" databases")
		return
	}

	defer lockAppName(req.App)()
	svc, err := rt.apps.GetDesiredService(ctx, req.App)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: replace database link: load app failed", err, slog.String("name", req.App))
		return
	}
	ref, linked := svc.DatabaseEnv[req.EnvVar]
	linked = linked && ref.Database == req.Replaces && ref.Field == req.Field
	att := svc.DatabaseAttachment
	attached := att != nil && att.EnvVar == req.EnvVar && att.DatabaseName == req.Replaces && att.Field == req.Field
	if !linked && !attached {
		writeError(w, http.StatusConflict, "the app's link changed since it was read, so it was not replaced")
		return
	}
	if rt.refuseModelOwned(w, r, req.App, req.EnvVar) || rt.refuseBindMountRun(w, r, svc.BindMounts, envrules.RunsCode(req.EnvVar)) {
		return
	}
	release, ok := rt.holdLinkedBranch(w, r, to)
	if !ok {
		return
	}
	defer release()
	if linked {
		err = rt.apps.SetServiceDatabaseEnvVar(ctx, req.App, req.EnvVar, &store.DatabaseEnvRef{Database: to, Field: req.Field})
	}
	if err == nil && attached {
		err = rt.apps.UpdateServiceDatabaseAttachment(ctx, req.App, &store.DatabaseAttachment{DatabaseName: to, EnvVar: req.EnvVar, Field: req.Field})
	}
	if err != nil {
		rt.internalError(w, "api: replace database link failed", err, slog.String("name", req.App))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{
		AppName: req.App, Kind: store.AppEventEnvChange, Keys: []string{req.EnvVar},
		Title:  "Moved to another database",
		Detail: fmt.Sprintf("%s now comes from %s instead of %s", req.EnvVar, to, req.Replaces),
	})
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, rt.externalizeConnection(ctx, rt.toAppConnectionResource(req.EnvVar, store.DatabaseEnvRef{Database: to, Field: req.Field}, target, svc.NodeID), external))
}
