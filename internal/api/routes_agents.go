package api

import "net/http"

// registerAgentRoutes wires AI agent identities. Every change is session only,
// so no token (agent or not) can create an agent, mint its token or approve it.
// The sign-in pair is public: it only opens a request a human must approve.
func (rt *Router) registerAgentRoutes(mux *http.ServeMux) {
	// ref: cbf9073b9370
	mux.HandleFunc("GET /api/v1/agents", rt.sessionOrRootToken(rt.handleListAgents))
	mux.HandleFunc("GET /api/v1/agents/me", rt.requireAbility(AbilityRead, rt.handleGetOwnAgent))
	mux.HandleFunc("GET /api/v1/agents/{id}", rt.sessionOrRootToken(rt.handleGetAgent))
	mux.HandleFunc("POST /api/v1/agents", rt.requireAuth(rt.handleCreateAgent))
	mux.HandleFunc("POST /api/v1/agents/sign-in/start", rt.handleAgentSignInStart)
	mux.HandleFunc("POST /api/v1/agents/sign-in/token", rt.handleAgentSignInToken)
	mux.HandleFunc("GET /api/v1/agents/sign-in/requests", rt.requireAuth(rt.handleListAgentSignIns))
	mux.HandleFunc("GET /api/v1/agents/sign-in/requests/{user_code}", rt.requireAuth(rt.handleGetAgentSignIn))
	mux.HandleFunc("POST /api/v1/agents/sign-in/requests/{user_code}/approve", rt.requireAuth(rt.writeBudget(rt.handleApproveAgentSignIn)))
	mux.HandleFunc("POST /api/v1/agents/sign-in/requests/{user_code}/deny", rt.requireAuth(rt.writeBudget(rt.handleDenyAgentSignIn)))
	mux.HandleFunc("POST /api/v1/agents/{id}/token", rt.requireAuth(rt.handleIssueAgentToken))
	mux.HandleFunc("POST /api/v1/agents/{id}/suspend", rt.requireAuth(rt.handleSuspendAgent))
	mux.HandleFunc("POST /api/v1/agents/{id}/resume", rt.requireAuth(rt.handleResumeAgent))
	mux.HandleFunc("POST /api/v1/agents/{id}/revoke", rt.requireAuth(rt.handleRevokeAgent))
	mux.HandleFunc("GET /api/v1/agents/{id}/budget", rt.sessionOrRootToken(rt.handleGetAgentBudget))
	mux.HandleFunc("GET /api/v1/agents/{id}/timeline", rt.sessionOrRootToken(rt.handleGetAgentTimeline))
	mux.HandleFunc("GET /api/v1/agents/{id}/session-plan", rt.sessionOrRootToken(rt.handleGetAgentSessionPlan))
	mux.HandleFunc("PUT /api/v1/agents/{id}/budget", rt.requireAuth(rt.handlePutAgentBudget))
	mux.HandleFunc("POST /api/v1/agents/{id}/production", rt.requireAuth(rt.handleAgentProduction))
}
