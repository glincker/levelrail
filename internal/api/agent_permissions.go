package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	msgAgentOutOfScope      = "agent writes are limited to the projects in agent.write_projects"
	msgAgentNoApprovals     = "this action needs a person's approval and approvals are unavailable, so it is refused"
	agentKindDestructive    = "destructive"
	agentProjectRoutePrefix = "/api/v1/projects/{id}/"
)

// destructiveVerbs match words of a route's last segment, so a new route of the same kind is gated by default.
var destructiveVerbs = []string{
	"abort", "apply", "bulk", "cancel", "canary", "clear", "delete", "drain", "gc", "move", "promote", "prune",
	"purge", "remove", "reset", "restore", "revoke", "rollback", "rotate", "stop", "sweep", "teardown", "unbind", "wipe",
}

func routePath(pattern string) string {
	// ref: cdb24c8cd8b9
	_, path, _ := strings.Cut(pattern, " ")
	return path
}

func isDestructiveAgentRequest(req agentRequest) bool {
	switch {
	case req.Method == http.MethodGet || req.Method == http.MethodHead || req.Ability == AbilityRead:
		return false
	case req.Method == http.MethodDelete:
		return true
	}
	path := routePath(req.Pattern)
	last := path[strings.LastIndex(path, "/")+1:]
	return slices.ContainsFunc(strings.Split(last, "-"), func(w string) bool { return slices.Contains(destructiveVerbs, w) })
}

// agentScopeRefusal refuses a change outside the writable projects. Anything whose project cannot be told is refused.
func (rt *Router) agentScopeRefusal(ctx context.Context, req agentRequest) (string, error) {
	if rt.runtimeSettings == nil || req.Method == http.MethodGet || req.Method == http.MethodHead ||
		req.Ability == AbilityRead || req.Ability == AbilityReadSensitive {
		return "", nil
	}
	scope, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentWriteScope)
	if err != nil {
		return "", err
	}
	if scope != runtimesettings.AgentWriteScopeProjects {
		return "", nil
	}
	project, err := rt.agentTargetProject(ctx, req)
	if err != nil {
		return "", err
	}
	if project == "" || !slices.Contains(rt.runtimeSettings.List(ctx, runtimesettings.KeyAgentWriteProjects), project) {
		return msgAgentOutOfScope, nil
	}
	return "", nil
}

// agentTargetProject is the project a change lands in, or "" for routes that name none or take the target from the body.
func (rt *Router) agentTargetProject(ctx context.Context, req agentRequest) (string, error) {
	path := routePath(req.Pattern)
	if strings.HasPrefix(path, agentProjectRoutePrefix) {
		if strings.HasSuffix(path, "/move") || strings.HasSuffix(path, "/promote") {
			return "", nil
		}
		return req.ProjectPathID, nil
	}
	kind := routeTarget(req.Pattern)
	if kind == "" || slices.Contains(agentBodyTargetRoutes, req.Pattern) {
		return "", nil
	}
	lookup := rt.aiControl.EnvironmentOfApp
	if kind == "database" {
		lookup = rt.aiControl.EnvironmentOfDatabase
	}
	ref, err := lookup(ctx, req.ResourceName)
	if err != nil || ref == nil {
		return "", err
	}
	return ref.ProjectID, nil
}

// agentHoldKey ties a one time approval to one agent, or to one token when the agent is only a label.
func agentHoldKey(rec *store.APIToken) string {
	if rec.AgentID != "" {
		return rec.AgentID
	}
	return "token:" + rec.ID
}

// agentDestructiveHold parks a destructive agent request until a person approves it. handled is false when it does not apply.
func (rt *Router) agentDestructiveHold(ctx context.Context, rec *store.APIToken, req agentRequest, r *http.Request) (bool, agentBudgetVerdict, error) {
	if rt.runtimeSettings == nil || !isDestructiveAgentRequest(req) {
		return false, agentBudgetVerdict{}, nil
	}
	on, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentDestructiveApproval)
	if err != nil {
		return true, agentBudgetVerdict{}, err
	}
	if on != "true" {
		return false, agentBudgetVerdict{}, nil
	}
	if rt.deployApprovals == nil {
		return true, agentBudgetVerdict{Reason: msgAgentNoApprovals}, nil
	}
	kind := agentActionKind(req)
	if kind == "" {
		kind = agentKindDestructive
	}
	verdict, err := rt.holdOrRelease(ctx, rec, req, r, kind, "destructive action, a person must approve it")
	return true, verdict, err
}
