package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const msgAgentOutsidePass = "this agent's task pass allows changes to its listed apps only"

// envAgentPassMaxApps bounds the stored list; a wider job needs a normal agent.
const (
	envAgentPassMaxApps     = "APP_AGENT_PASS_MAX_APPS" //nolint:gosec // env var name, not a credential
	defaultAgentPassMaxApps = 20
)

// agentLifetime takes days or hours, never both, within the instance maximum.
func agentLifetime(days, hours, defDays, maxDays int) (time.Duration, error) {
	// ref: a58eb1e322ba
	const day = 24 * time.Hour
	switch {
	case days != 0 && hours != 0:
		return 0, errors.New("set expires_in_days or expires_in_hours, not both")
	case hours != 0:
		if hours < 1 || hours > maxDays*24 {
			return 0, fmt.Errorf("expires_in_hours must be from 1 to %d", maxDays*24)
		}
		return time.Duration(hours) * time.Hour, nil
	case days == 0:
		return time.Duration(defDays) * day, nil
	case days < 1 || days > maxDays:
		return 0, fmt.Errorf("expires_in_days must be from 1 to %d", maxDays)
	}
	return time.Duration(days) * day, nil
}

// saveAgentPass stores the app list, writing the response and returning false when it cannot.
func (rt *Router) saveAgentPass(w http.ResponseWriter, r *http.Request, agentID string, apps []string) bool {
	if apps == nil {
		return true
	}
	maxApps := envPositiveInt(envAgentPassMaxApps, defaultAgentPassMaxApps)
	apps = slices.Compact(slices.Sorted(slices.Values(apps)))
	if len(apps) == 0 || len(apps) > maxApps || slices.ContainsFunc(apps, func(a string) bool { return strings.TrimSpace(a) == "" }) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("apps must name from 1 to %d apps", maxApps))
		return false
	}
	// Each app must exist and be visible to the owner making the pass.
	for _, name := range apps {
		if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusBadRequest, "unknown app in apps")
			return false
		} else if err != nil {
			rt.internalError(w, "api: agent pass: load app", err)
			return false
		}
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown app in apps"), appRefs(apps)...) {
		return false
	}
	if err := rt.agents.SetAgentPassApps(r.Context(), agentID, apps); err != nil {
		rt.internalError(w, "api: save agent pass failed", err)
		return false
	}
	return true
}

func (rt *Router) agentPassApps(ctx context.Context, agentID string) ([]string, error) {
	apps, err := rt.agents.AgentPassApps(ctx, agentID)
	if err != nil {
		return nil, fmt.Errorf("api: load agent pass: %w", err)
	}
	return apps, nil
}

// agentPassRoutes are the only changes a task pass may make, each on the app its path names.
// A new route is refused until it is listed here.
var agentPassRoutes = routeSet(
	"PUT /api/v1/apps/{name}",
	"POST /api/v1/apps/{name}/deploys",
	"POST /api/v1/apps/{name}/deploys/from-cache",
	"POST /api/v1/apps/{name}/deploys/{deployId}/cancel",
	"POST /api/v1/apps/{name}/deploys/{deployId}/rollback",
	"POST /api/v1/apps/{name}/builds",
	"POST /api/v1/apps/{name}/builds/{id}/cancel",
	"POST /api/v1/apps/{name}/builds/{id}/retry",
	"POST /api/v1/apps/{name}/uploads",
	"POST /api/v1/apps/{name}/deploy-spec",
	"POST /api/v1/apps/{name}/compose",
	"POST /api/v1/apps/{name}/git-source/deploy",
	"POST /api/v1/apps/{name}/apply-pending",
	"POST /api/v1/apps/{name}/restart",
	"POST /api/v1/apps/{name}/containers/{id}/restart",
	"POST /api/v1/apps/{name}/start",
	"POST /api/v1/apps/{name}/stop",
	"POST /api/v1/apps/{name}/resume",
	"POST /api/v1/apps/{name}/processes/release/retry",
	"PUT /api/v1/apps/{name}/env",
	"POST /api/v1/apps/{name}/env/apply",
	"PUT /api/v1/apps/{name}/secrets/{key}",
	"DELETE /api/v1/apps/{name}/secrets/{key}",
	"PUT /api/v1/apps/{name}/health",
	"POST /api/v1/apps/{name}/health/detect",
	"POST /api/v1/apps/{name}/previews",
	"POST /api/v1/apps/{name}/previews/{number}/redeploy",
	"POST /api/v1/apps/{name}/previews/{number}/teardown",
)

// agentPassPureReads are POSTs that store nothing. Any other POST counts as a change.
var agentPassPureReads = routeSet(
	"POST /api/v1/action-links/inspect",
	"POST /api/v1/apps/{name}/action-links/inspect",
	"POST /api/v1/apps/{name}/preflight",
	"POST /api/v1/apps/{name}/validate-spec",
	"POST /api/v1/apps/{name}/exposure/preview",
	"POST /api/v1/apps/{name}/exposure/check",
	"POST /api/v1/apps/{name}/git-source/affected",
	"POST /api/v1/apps/{name}/env/reveal",
	"POST /api/v1/apps/{name}/env/export",
	"POST /api/v1/apps/{name}/secrets/{key}/reveal",
	"POST /api/v1/apps/{name}/env/contract/check",
	"POST /api/v1/apps/{name}/log-pipeline/preview",
	"POST /api/v1/apps/{name}/static-routes/test",
	"POST /api/v1/apps/{name}/static-routes/lint",
)

func agentPassChanges(req agentRequest) bool {
	readAbility := req.Ability == AbilityRead || req.Ability == AbilityReadSensitive
	switch req.Method {
	case http.MethodGet, http.MethodHead:
		return !readAbility
	case http.MethodPost:
		_, pure := agentPassPureReads[req.Pattern]
		return !readAbility || !pure
	}
	return true
}

// agentPassRefusal only narrows: with a pass, a change must be a listed route on a listed app.
func (rt *Router) agentPassRefusal(ctx context.Context, rec *store.APIToken, req agentRequest) (string, error) {
	if rec.AgentID == "" || req.PassChecked || !agentPassChanges(req) {
		return "", nil
	}
	apps, err := rt.agentPassApps(ctx, rec.AgentID)
	if err != nil || len(apps) == 0 {
		return "", err
	}
	if _, ok := agentPassRoutes[req.Pattern]; !ok || !slices.Contains(apps, req.ResourceName) {
		return msgAgentOutsidePass, nil
	}
	return "", nil
}

type agentCallKey struct{}

// withAgentCall keeps the agent's token on the request, for checks on targets named in the body.
func withAgentCall(ctx context.Context, rec *store.APIToken) context.Context {
	if rec.AgentName == "" {
		return ctx
	}
	return context.WithValue(ctx, agentCallKey{}, rec)
}

func agentCallFrom(ctx context.Context) *store.APIToken {
	rec, _ := ctx.Value(agentCallKey{}).(*store.APIToken)
	return rec
}

// refuseAgentTargets applies the agent limits to every body-named app. Group members skip only the
// pass list; a new "<app>-<key>" name is covered by the path app's own check.
func (rt *Router) refuseAgentTargets(w http.ResponseWriter, r *http.Request, appName string, member map[string]bool, names []string) bool {
	rec := agentCallFrom(r.Context())
	if rec == nil {
		return true
	}
	var apps []string
	if rec.AgentID != "" {
		var err error
		if apps, err = rt.agentPassApps(r.Context(), rec.AgentID); err != nil {
			rt.internalError(w, "api: agent targets: load pass", err)
			return false
		}
	}
	for _, n := range names {
		if n == appName {
			continue
		}
		_, err := rt.apps.GetDesiredService(r.Context(), n)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: agent targets: load app", err)
			return false
		}
		if err != nil {
			if strings.HasPrefix(n, appName+"-") {
				continue
			}
			if len(apps) > 0 {
				writeAgentRefusal(w, http.StatusForbidden, msgAgentOutsidePass)
				return false
			}
		}
		reason, rerr := rt.agentAccessRefusal(r.Context(), rec, agentRequest{
			Ability: AbilityDeploy, Method: http.MethodPost, Path: "/api/v1/apps/" + n + "/deploys",
			Pattern: "POST /api/v1/apps/{name}/deploys", ResourceKind: "app", ResourceName: n, PassChecked: member[n],
		})
		if rerr != nil {
			rt.internalError(w, "api: agent targets: decision failed", rerr)
			return false
		}
		if reason != "" {
			writeAgentRefusal(w, http.StatusForbidden, reason)
			return false
		}
	}
	return true
}

// refusePassDatabaseRefs stops a task pass from linking a database the path app does not already use.
func (rt *Router) refusePassDatabaseRefs(w http.ResponseWriter, r *http.Request, appName string, databases []string) bool {
	rec := agentCallFrom(r.Context())
	if rec == nil || rec.AgentID == "" || len(databases) == 0 {
		return true
	}
	apps, err := rt.agentPassApps(r.Context(), rec.AgentID)
	if err != nil {
		rt.internalError(w, "api: agent database refs: load pass", err)
		return false
	}
	if len(apps) == 0 {
		return true
	}
	members, err := rt.appGroups.ListServicesByApp(r.Context(), appName)
	if err != nil {
		rt.internalError(w, "api: agent database refs: list members", err)
		return false
	}
	if own, err := rt.apps.GetDesiredService(r.Context(), appName); err == nil {
		members = append(members, *own)
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: agent database refs: load app", err)
		return false
	}
	linked := map[string]bool{}
	for _, m := range members {
		for _, ref := range m.DatabaseEnv {
			linked[ref.Database] = true
		}
		if m.DatabaseAttachment != nil {
			linked[m.DatabaseAttachment.DatabaseName] = true
		}
	}
	if slices.ContainsFunc(databases, func(d string) bool { return !linked[d] }) {
		writeAgentRefusal(w, http.StatusForbidden, msgAgentOutsidePass)
		return false
	}
	return true
}

// authorizeAgentRefs applies the agent limits to what a write names in its body, writing the refusal.
// People pass. Pass only refs the resource does not already hold.
func (rt *Router) authorizeAgentRefs(w http.ResponseWriter, r *http.Request, refs ...resourceRef) bool {
	reason, err := rt.agentRefsRefusal(r, refs...)
	if err != nil {
		rt.internalError(w, "api: agent body refs: decision failed", err)
		return false
	}
	if reason != "" {
		writeAgentRefusal(w, http.StatusForbidden, reason)
		return false
	}
	return true
}

// agentRefsRefusal skips reads, the path's own resource (its route gate saw it) and names that do not exist.
func (rt *Router) agentRefsRefusal(r *http.Request, refs ...resourceRef) (string, error) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return "", nil
	}
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		return "", fmt.Errorf("resolve caller token: %w", err)
	}
	if rec == nil || rec.AgentName == "" || rt.aiControl == nil {
		return "", nil
	}
	for _, ref := range refs {
		reason, err := rt.agentRefRefusal(r, rec, ref)
		if err != nil || reason != "" {
			return reason, err
		}
	}
	return "", nil
}

func (rt *Router) agentRefRefusal(r *http.Request, rec *store.APIToken, ref resourceRef) (string, error) {
	if ref.id == "" {
		return "", nil
	}
	req := agentRequest{Ability: AbilityDeploy, Method: http.MethodPost, ResourceKind: string(ref.kind), ResourceName: ref.id}
	switch ref.kind {
	case refKindApp:
		if routeTarget(r.Pattern) == "app" && ref.id == r.PathValue("name") {
			return "", nil
		}
		req.Pattern, req.Path = "POST /api/v1/apps/{name}/deploys", "/api/v1/apps/"+ref.id+"/deploys"
	case refKindDatabase:
		if routeTarget(r.Pattern) == "database" && ref.id == r.PathValue("name") {
			return "", nil
		}
		req.Ability, req.PassChecked = AbilityWrite, true
		req.Pattern, req.Path = "POST /api/v1/databases/{name}", "/api/v1/databases/"+ref.id
	case refKindProject:
		// A project has no environment kind, so only the write scope applies.
		return rt.agentScopeRefusal(r.Context(), agentRequest{Ability: AbilityDeploy, Method: http.MethodPost, Pattern: "POST /api/v1/projects/{id}", ProjectPathID: ref.id})
	default:
		return "", nil
	}
	exists, err := rt.agentTargetExists(r.Context(), string(ref.kind), ref.id)
	if err != nil || !exists {
		return "", err
	}
	return rt.agentAccessRefusal(r.Context(), rec, req)
}
