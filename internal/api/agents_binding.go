package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const msgAgentNoProduction = "this agent has no production reach: a second admin must approve it; until then it cannot touch production resources or make changes outside a non-production app or database"

// agentGrantableAbilities excludes root, secret writes (they can mint other credentials) and token only abilities.
var agentGrantableAbilities = []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityDeploy}

// capAgentAbilities is the token's abilities limited to the agent ceiling and to what the owner holds now.
func capAgentAbilities(token, ceiling, owner []string) []string {
	// ref: b0323faa55ff
	out := []string{}
	for _, a := range agentGrantableAbilities {
		if hasAbility(token, a) && slices.Contains(ceiling, a) && hasAbility(owner, a) {
			out = append(out, a)
		}
	}
	return out
}

// bindAgent applies the linked agent to a token record. Unlinked tokens are
// untouched; any lookup failure is returned so callers refuse the request.
func (rt *Router) bindAgent(ctx context.Context, rec *store.APIToken) error {
	a, err := rt.agents.AgentForToken(ctx, rec.ID)
	if errors.Is(err, store.ErrAgentNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("api: resolve agent for token %q: %w", rec.ID, err)
	}
	rec.AgentID, rec.AgentName = a.ID, a.Name
	rec.AgentProduction = a.ProductionApprovedBy != "" && a.ProductionApprovedBy != a.OwnerUserID
	now := time.Now()
	dead := func() {
		rec.Abilities, rec.RevokedAt = []string{}, &now
	}
	if a.Status != store.AgentStatusActive || !a.ExpiresAt.After(now) || rec.OwnerUserID != a.OwnerUserID {
		dead()
		return nil
	}
	owner, err := rt.auth.GetUserByID(ctx, a.OwnerUserID)
	if errors.Is(err, store.ErrUserNotFound) {
		dead()
		return nil
	}
	if err != nil {
		return fmt.Errorf("api: load agent owner: %w", err)
	}
	rec.Abilities = capAgentAbilities(rec.Abilities, a.Abilities, owner.Abilities)
	return nil
}

// agentBodyTargetRoutes name an app in the path but take the environment they change from the body.
var agentBodyTargetRoutes = []string{
	"POST /api/v1/apps/{name}/promote",
	"POST /api/v1/apps/{name}/clone",
	"PUT /api/v1/apps/{name}/environment",
	"PUT /api/v1/databases/{name}/environment",
	"PUT /api/v1/apps/{name}/project",
	"PUT /api/v1/databases/{name}/project",
}

// agentProjectMoveRoutes have a handler that checks the project in the body (authorizeAgentDestination),
// so the write scope judges the project the target leaves.
var agentProjectMoveRoutes = []string{
	"PUT /api/v1/apps/{name}/project",
	"PUT /api/v1/databases/{name}/project",
}

// routeTarget is the app or database the matched route declares through its {name} parameter.
func routeTarget(pattern string) string {
	_, path, _ := strings.Cut(pattern, " ")
	for kind, prefix := range map[string]string{"app": "/api/v1/apps/{name}", "database": "/api/v1/databases/{name}"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return kind
		}
	}
	return ""
}

// agentProductionRefusal limits an agent without production reach. A change passes only when its route
// names an existing app or database outside production; reads are decided by agentReadRefusal.
func (rt *Router) agentProductionRefusal(ctx context.Context, rec *store.APIToken, req agentRequest) (string, error) {
	if rec.AgentID == "" || rec.AgentProduction {
		return "", nil
	}
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		return rt.agentReadRefusal(ctx, req)
	}
	kind, name := routeTarget(req.Pattern), req.ResourceName
	if kind == "" || slices.Contains(agentBodyTargetRoutes, req.Pattern) {
		return msgAgentNoProduction, nil
	}
	exists, err := rt.agentTargetExists(ctx, kind, name)
	if err != nil {
		return "", err
	}
	if !exists {
		return msgAgentNoProduction, nil
	}
	env, err := rt.agentEnvironmentKind(ctx, kind, name)
	if err != nil {
		return "", err
	}
	if env == agentProductionEnvKind {
		return msgAgentNoProduction, nil
	}
	return "", nil
}

func (rt *Router) agentTargetExists(ctx context.Context, kind, name string) (bool, error) {
	if name == "" {
		return false, nil
	}
	var err error
	if kind == "database" {
		_, err = rt.aiControl.GetDesiredDatabase(ctx, name)
	} else {
		_, err = rt.aiControl.GetDesiredService(ctx, name)
	}
	if errors.Is(err, store.ErrDatabaseNotFound) || errors.Is(err, store.ErrServiceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: look up agent target: %w", err)
	}
	return true, nil
}

const agentProductionEnvKind = "production"

// noteAgentRequest attributes a linked agent's request to its owner and records activity.
func (rt *Router) noteAgentRequest(r *http.Request, rec *store.APIToken) *http.Request {
	r = r.WithContext(withAgentCall(r.Context(), rec))
	if rec.AgentID == "" {
		return r
	}
	if err := rt.agents.TouchAgent(r.Context(), rec.AgentID); err != nil {
		rt.logger.Warn("api: touch agent failed", slog.String("error", err.Error()), slog.String("agent_id", rec.AgentID))
	}
	return r.WithContext(withOnBehalfOf(r.Context(), "user:"+rec.OwnerUserID))
}
