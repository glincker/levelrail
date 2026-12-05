package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

type aiControlResource struct {
	Mode            string   `json:"mode"`
	AllowedEnvKinds []string `json:"allowed_env_kinds"`
	EnvKinds        []string `json:"env_kinds"`
	AdminAvailable  bool     `json:"admin_available"`
	AgentTokenCount int      `json:"agent_token_count"`
	CallerIsAgent   bool     `json:"caller_is_agent"`
	UpdatedAt       string   `json:"updated_at"`
	UpdatedBy       string   `json:"updated_by"`
}

type updateAIControlRequest struct {
	Mode            string   `json:"mode"`
	AllowedEnvKinds []string `json:"allowed_env_kinds"`
}

type revokeAgentTokensResponse struct {
	Revoked int `json:"revoked"`
}

func (rt *Router) aiControlResource(r *http.Request, s store.AIControlSettings) (aiControlResource, error) {
	count, err := rt.aiControl.CountAgentTokens(r.Context(), AIAssistantTokenName, AIAssistantAgentName)
	if err != nil {
		return aiControlResource{}, fmt.Errorf("api: ai control: %w", err)
	}
	kinds := s.AllowedEnvKinds
	if kinds == nil {
		kinds = []string{}
	}
	return aiControlResource{
		Mode: s.Mode, AllowedEnvKinds: kinds, EnvKinds: store.EnvironmentKinds,
		AdminAvailable:  experimental.Enabled(experimental.AIControl),
		AgentTokenCount: count, CallerIsAgent: rt.callerIsAgent(r), UpdatedAt: s.UpdatedAt, UpdatedBy: s.UpdatedBy,
	}, nil
}

// callerIsAgent reports whether the request carries a labeled agent token, the only kind the AI control mode governs.
// A failed lookup counts as an agent, so an unknown bearer never gets the wider right.
func (rt *Router) callerIsAgent(r *http.Request) bool {
	token, ok := bearerToken(r)
	if !ok {
		return false
	}
	rec, err := rt.lookupBearerToken(r.Context(), token)
	return err != nil || rec.AgentName != ""
}

// handleGetAIControl handles GET /api/v1/settings/ai-control.
func (rt *Router) handleGetAIControl(w http.ResponseWriter, r *http.Request) {
	s, err := rt.aiControl.GetAIControlSettings(r.Context())
	if err == nil {
		var res aiControlResource
		if res, err = rt.aiControlResource(r, s); err == nil {
			writeJSON(w, http.StatusOK, res)
			return
		}
	}
	rt.internalError(w, "api: get ai control failed", err)
}

// handleUpdateAIControl handles PUT /api/v1/settings/ai-control.
func (rt *Router) handleUpdateAIControl(w http.ResponseWriter, r *http.Request) {
	var req updateAIControlRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !store.ValidAIControlMode(req.Mode) {
		writeError(w, http.StatusBadRequest, "mode must be one of off, observe, operate, admin")
		return
	}
	if req.Mode == store.AIControlModeAdmin && !experimental.Enabled(experimental.AIControl) {
		writeError(w, http.StatusBadRequest, "admin mode requires the experimental feature ai-control to be enabled")
		return
	}
	for _, k := range req.AllowedEnvKinds {
		if !slices.Contains(store.EnvironmentKinds, k) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown environment kind %q", k))
			return
		}
	}
	kinds := slices.Compact(slices.Sorted(slices.Values(req.AllowedEnvKinds)))
	_, _, actorName, _ := rt.currentActor(r)
	if err := rt.aiControl.UpdateAIControlSettings(r.Context(), req.Mode, kinds, actorName); err != nil {
		rt.internalError(w, "api: update ai control failed", err)
		return
	}
	rt.aiControlCache.invalidate()
	rt.handleGetAIControl(w, r)
}

// handleRevokeAgentTokens handles POST /api/v1/settings/ai-control/revoke-agent-tokens.
func (rt *Router) handleRevokeAgentTokens(w http.ResponseWriter, r *http.Request) {
	_, _, actor, _ := rt.currentActor(r)
	rt.agentSignIn.redeemMu.Lock()
	defer rt.agentSignIn.redeemMu.Unlock()
	if err := rt.agents.RevokeAllAgents(r.Context(), actor); err != nil {
		rt.internalError(w, "api: revoke agents failed", err)
		return
	}
	n, err := rt.aiControl.RevokeAgentTokens(r.Context(), AIAssistantTokenName, AIAssistantAgentName)
	if err != nil {
		rt.internalError(w, "api: revoke agent tokens failed", err)
		return
	}
	writeJSON(w, http.StatusOK, revokeAgentTokensResponse{Revoked: n})
}
