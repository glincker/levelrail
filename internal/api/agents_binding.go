package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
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

// agentProductionRefusal limits an agent without production reach. Requests that name no app or database
// cannot be placed in an environment, so only reads pass.
func (rt *Router) agentProductionRefusal(ctx context.Context, rec *store.APIToken, req agentRequest) (string, error) {
	if rec.AgentID == "" || rec.AgentProduction {
		return "", nil
	}
	if req.ResourceKind == "" {
		if req.Method == http.MethodGet || req.Method == http.MethodHead {
			return "", nil
		}
		return msgAgentNoProduction, nil
	}
	kind, err := rt.agentEnvironmentKind(ctx, req.ResourceKind, req.ResourceName)
	if err != nil {
		return "", err
	}
	if kind == agentProductionEnvKind {
		return msgAgentNoProduction, nil
	}
	return "", nil
}

const agentProductionEnvKind = "production"

// noteAgentRequest attributes a linked agent's request to its owner and records activity.
func (rt *Router) noteAgentRequest(r *http.Request, rec *store.APIToken) *http.Request {
	if rec.AgentID == "" {
		return r
	}
	if err := rt.agents.TouchAgent(r.Context(), rec.AgentID); err != nil {
		rt.logger.Warn("api: touch agent failed", slog.String("error", err.Error()), slog.String("agent_id", rec.AgentID))
	}
	return r.WithContext(withOnBehalfOf(r.Context(), "user:"+rec.OwnerUserID))
}
