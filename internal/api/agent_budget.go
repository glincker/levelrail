package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const auditAgentBudgetSet = "agent.budget.set"

// AgentBudgetStore is the store surface of agent daily action caps.
type AgentBudgetStore interface {
	GetAgentBudget(ctx context.Context, id, day string) (store.AgentBudget, error)
	SetAgentBudget(ctx context.Context, id string, maxDeploys, maxDeletes int) error
	ConsumeAgentAction(ctx context.Context, id, day, kind string, limit int) (bool, error)
}

type agentBudgetResource struct {
	MaxDeploysPerDay int    `json:"max_deploys_per_day"`
	MaxDeletesPerDay int    `json:"max_deletes_per_day"`
	UsedDeploys      int    `json:"used_deploys"`
	UsedDeletes      int    `json:"used_deletes"`
	Day              string `json:"day"`
	ResetsAt         string `json:"resets_at"`
}

type agentBudgetRequest struct {
	MaxDeploysPerDay int `json:"max_deploys_per_day"`
	MaxDeletesPerDay int `json:"max_deletes_per_day"`
}

// agentDeployRoutes are the changes that count as one deploy against an agent's daily cap.
var agentDeployRoutes = []string{
	"POST /api/v1/apps/{name}/deploys",
	"POST /api/v1/apps/{name}/deploys/from-cache",
	"POST /api/v1/apps/{name}/deploys/{deployId}/rollback",
	"POST /api/v1/apps/{name}/deploys/{deployId}/rollback-lock",
	"POST /api/v1/apps/{name}/promote",
}

func agentBudgetDay(now time.Time) string { return now.UTC().Format("2006-01-02") }

func agentActionKind(req agentRequest) string {
	// ref: fe507098d1e9
	switch {
	case req.Method == http.MethodDelete:
		return store.AgentActionDelete
	case slices.Contains(agentDeployRoutes, req.Pattern):
		return store.AgentActionDeploy
	}
	return ""
}

func (rt *Router) agentBudgets() (AgentBudgetStore, bool) {
	b, ok := rt.agents.(AgentBudgetStore)
	return b, ok
}

// agentBudgetRefusal counts a linked agent's deploy or delete and returns why it is held
// once the day's cap is used up, or "" when it may proceed.
func (rt *Router) agentBudgetRefusal(ctx context.Context, rec *store.APIToken, req agentRequest) (string, error) {
	kind := agentActionKind(req)
	budgets, ok := rt.agentBudgets()
	if kind == "" || rec.AgentID == "" || !ok {
		return "", nil
	}
	now := time.Now()
	day := agentBudgetDay(now)
	b, err := budgets.GetAgentBudget(ctx, rec.AgentID, day)
	if err != nil {
		return "", fmt.Errorf("api: read agent budget: %w", err)
	}
	limit := b.MaxDeploysPerDay
	if kind == store.AgentActionDelete {
		limit = b.MaxDeletesPerDay
	}
	allowed, err := budgets.ConsumeAgentAction(ctx, rec.AgentID, day, kind, limit)
	if err != nil {
		return "", fmt.Errorf("api: count agent action: %w", err)
	}
	if allowed {
		return "", nil
	}
	return fmt.Sprintf("this agent reached its daily cap of %d %ss: its owner can raise the cap or wait until 00:00 UTC", limit, kind), nil
}

func agentBudgetResourceFor(b store.AgentBudget, now time.Time) agentBudgetResource {
	next := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day()+1, 0, 0, 0, 0, time.UTC)
	return agentBudgetResource{
		MaxDeploysPerDay: b.MaxDeploysPerDay, MaxDeletesPerDay: b.MaxDeletesPerDay,
		UsedDeploys: b.UsedDeploys, UsedDeletes: b.UsedDeletes,
		Day: agentBudgetDay(now), ResetsAt: next.Format(time.RFC3339),
	}
}

// handleGetAgentBudget returns an agent's daily deploy and delete caps and how much of today it used.
func (rt *Router) handleGetAgentBudget(w http.ResponseWriter, r *http.Request) {
	a, ok := rt.loadAgentFor(w, r)
	budgets, has := rt.agentBudgets()
	if !ok || !has {
		return
	}
	now := time.Now()
	b, err := budgets.GetAgentBudget(r.Context(), a.ID, agentBudgetDay(now))
	if err != nil {
		rt.internalError(w, "api: read agent budget failed", err)
		return
	}
	writeJSON(w, http.StatusOK, agentBudgetResourceFor(b, now))
}

// handlePutAgentBudget sets an agent's daily deploy and delete caps; 0 removes a cap.
func (rt *Router) handlePutAgentBudget(w http.ResponseWriter, r *http.Request) {
	var req agentBudgetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MaxDeploysPerDay < 0 || req.MaxDeletesPerDay < 0 {
		writeError(w, http.StatusBadRequest, "caps must be whole numbers of 0 or more")
		return
	}
	a, ok := rt.loadAgentFor(w, r)
	budgets, has := rt.agentBudgets()
	if !ok || !has {
		return
	}
	if err := budgets.SetAgentBudget(r.Context(), a.ID, req.MaxDeploysPerDay, req.MaxDeletesPerDay); err != nil {
		rt.internalError(w, "api: set agent budget failed", err)
		return
	}
	rt.auditAgent(r, auditAgentBudgetSet, *a, http.StatusOK)
	now := time.Now()
	b, err := budgets.GetAgentBudget(r.Context(), a.ID, agentBudgetDay(now))
	if err != nil {
		rt.internalError(w, "api: read agent budget failed", err)
		return
	}
	writeJSON(w, http.StatusOK, agentBudgetResourceFor(b, now))
}
