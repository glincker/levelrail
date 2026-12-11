package api

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/iac"
)

// systemCallerKey carries the in-process principal of a background worker. Only code in this
// package can set it, so no request input can ever produce one.
type systemCallerKey struct{}

// systemRoute is one route a system caller may use and the single ability it is held to.
type systemRoute struct {
	ability string
	scope   string
}

const (
	systemScopeApp      = "app"
	systemScopeDatabase = "database"
)

// restoreScheduleRoutes is the whole authority of the restore schedule worker: capture
// reads, backup triggers and pins on the named resources of one project, nothing else.
var restoreScheduleRoutes = map[string]systemRoute{
	"GET /api/v1/apps/{name}/deploy-attempts":                             {AbilityRead, systemScopeApp},
	"GET /api/v1/apps/{name}/env/revisions":                               {AbilityReadSensitive, systemScopeApp},
	"PUT /api/v1/apps/{name}/deploys/{deployId}/pin":                      {AbilityDeploy, systemScopeApp},
	"DELETE /api/v1/apps/{name}/deploys/{deployId}/pin":                   {AbilityDeploy, systemScopeApp},
	"POST /api/v1/apps/{name}/volumes/{volume}/backups":                   {AbilityWriteSensitive, systemScopeApp},
	"GET /api/v1/apps/{name}/volumes/{volume}/backups":                    {AbilityRead, systemScopeApp},
	"PUT /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/pin":    {AbilityWriteSensitive, systemScopeApp},
	"DELETE /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/pin": {AbilityWriteSensitive, systemScopeApp},
	"POST /api/v1/databases/{name}/backups":                               {AbilityWriteSensitive, systemScopeDatabase},
	"GET /api/v1/databases/{name}/backups":                                {AbilityRead, systemScopeDatabase},
	"PUT /api/v1/databases/{name}/backups/{historyId}/pin":                {AbilityWriteSensitive, systemScopeDatabase},
	"DELETE /api/v1/databases/{name}/backups/{historyId}/pin":             {AbilityWriteSensitive, systemScopeDatabase},
}

// systemCaller is instance scoped with no team or policy standing: it may touch only the
// listed apps and databases of one project, through restoreScheduleRoutes.
type systemCaller struct {
	routes    map[string]systemRoute
	apps      map[string]bool
	databases map[string]bool
}

func systemCallerFrom(ctx context.Context) (systemCaller, bool) {
	// ref: 24596dc91020
	sc, ok := ctx.Value(systemCallerKey{}).(systemCaller)
	return sc, ok
}

// permits is false for any route outside the allowlist, any other ability than the route's own, and any resource outside the project.
func (sc systemCaller) permits(r *http.Request, required string) bool {
	route, ok := sc.routes[r.Pattern]
	if !ok || route.ability != required {
		return false
	}
	name := r.PathValue("name")
	switch route.scope {
	case systemScopeApp:
		return sc.apps[name]
	case systemScopeDatabase:
		return sc.databases[name]
	}
	return false
}

// serveSystemCaller replaces the credential checks for a worker call: the allowlist decides, and the call is audited as the system actor.
func (rt *Router) serveSystemCaller(w http.ResponseWriter, r *http.Request, sc systemCaller, required string, next http.HandlerFunc) {
	if !sc.permits(r, required) {
		writeError(w, http.StatusForbidden, "this route is not available to the restore schedule")
		return
	}
	rt.callAudited(w, r, required, "system", restoreScheduleActorID, restoreScheduleActorName, next)
}

// systemDoer is an iac.Doer for background workers: the same handler chain, a scoped system principal instead of replayed credentials.
type systemDoer struct {
	inner  *loopbackDoer
	caller systemCaller
}

func (rt *Router) restoreScheduleDoer(apps, databases []string) iac.Doer {
	caller := systemCaller{routes: restoreScheduleRoutes, apps: map[string]bool{}, databases: map[string]bool{}}
	for _, a := range apps {
		caller.apps[a] = true
	}
	for _, d := range databases {
		caller.databases[d] = true
	}
	orig := &http.Request{Header: http.Header{}, RemoteAddr: "127.0.0.1:0", Host: "localhost"}
	return systemDoer{inner: &loopbackDoer{h: rt.loopbackHandler(), orig: orig}, caller: caller}
}

func (s systemDoer) Do(ctx context.Context, method, path string, body, out any) error {
	return s.inner.Do(context.WithValue(ctx, systemCallerKey{}, s.caller), method, path, body, out)
}
