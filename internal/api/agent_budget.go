package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const auditAgentBudgetSet = "agent.budget.set"

// AgentBudgetStore is the store surface of agent daily action caps.
type AgentBudgetStore interface {
	GetAgentBudget(ctx context.Context, id, day string) (store.AgentBudget, error)
	SetAgentBudget(ctx context.Context, id string, maxDeploys, maxDeletes int) error
	ConsumeAgentAction(ctx context.Context, id, day, kind string, limit int) (bool, error)
	SetAgentOnExceed(ctx context.Context, id, onExceed string) error
	RecordReleasedAgentAction(ctx context.Context, id, day, kind string) error
}

type agentBudgetResource struct {
	MaxDeploysPerDay int    `json:"max_deploys_per_day"`
	MaxDeletesPerDay int    `json:"max_deletes_per_day"`
	UsedDeploys      int    `json:"used_deploys"`
	UsedDeletes      int    `json:"used_deletes"`
	Day              string `json:"day"`
	ResetsAt         string `json:"resets_at"`
	// OnExceed is refuse (answer 429) or hold (park the request as an approval).
	OnExceed string `json:"on_exceed"`
}

type agentBudgetRequest struct {
	MaxDeploysPerDay int `json:"max_deploys_per_day"`
	MaxDeletesPerDay int `json:"max_deletes_per_day"`
	// OnExceed is optional: empty keeps the current choice.
	OnExceed string `json:"on_exceed,omitempty"`
}

// agentBudgetVerdict is the outcome of counting one agent action: allowed (zero value),
// refused with a reason, or held as the approval named in Held.
type agentBudgetVerdict struct {
	Reason string
	Held   *store.DeployApproval
	// Moved names the app parts that changed since an approval was given, so it no longer covers the request.
	Moved []string
}

// agentDeployRoutes are the changes that count as one deploy against an agent's daily cap.
var agentDeployRoutes = []string{
	"POST /api/v1/apps/{name}/deploys",
	"POST /api/v1/apps/{name}/deploys/from-cache",
	"POST /api/v1/apps/{name}/deploys/{deployId}/rollback",
	"POST /api/v1/apps/{name}/deploys/{deployId}/rollback-lock",
	"POST /api/v1/apps/{name}/promote",
	"POST /api/v1/apps/{name}/candidate",
	"POST /api/v1/apps/{name}/candidate/promote",
	"POST /api/v1/apps/{name}/canary",
	"POST /api/v1/apps/{name}/canary/promote",
	"POST /api/v1/apps/{name}/split",
	"POST /api/v1/apps/{name}/split/promote",
	"POST /api/v1/apps",
	"PUT /api/v1/apps/{name}/canary",
	"PUT /api/v1/apps/{name}/split",
	"POST /api/v1/apps/{name}/deploys/{deployId}/publish",
	"POST /api/v1/apps/{name}/deploys/{deployId}/rollback-with-data",
	"POST /api/v1/apps/{name}/rollout/abort",
	"POST /api/v1/apps/{name}/scheduled-deploys",
	"PATCH /api/v1/apps/{name}/scheduled-deploys/{id}",
	"PUT /api/v1/apps/{name}/rebuild-schedule",
	"POST /api/v1/apps/{name}/builds",
	"POST /api/v1/apps/{name}/branch-deploys/local",
	"POST /api/v1/apps/{name}/previews",
	"POST /api/v1/apps/{name}/previews/{number}/redeploy",
	"POST /api/v1/apps/{name}/builds/{id}/retry",
	"POST /api/v1/apps/{name}/git-source/deploy",
	"POST /api/v1/apps/{name}/webhook-deliveries/{id}/replay",
	"POST /api/v1/apps/{name}/base-image/rebuild",
	"POST /api/v1/apps/{name}/advisory-refresh",
	"POST /api/v1/apps/{name}/tracing/switch",
	"POST /api/v1/apps/{name}/deploy-spec",
	"POST /api/v1/apps/{name}/compose",
	"POST /api/v1/apps/{name}/compose/redeploy",
	"POST /api/v1/apps/{name}/compose/upload",
	"POST /api/v1/apps/{name}/compose/rollback",
	"POST /api/v1/apps/{name}/compose-source/deploy",
	"POST /api/v1/apps/{name}/template-upgrade",
	"POST /api/v1/service-templates/{id}/deploy",
	"POST /api/v1/service-templates/{id}/install",
	"POST /api/v1/static-sites/{name}/deploys/{deployId}/promote",
	"POST /api/v1/functions/{name}/rollback",
	"POST /api/v1/projects/{id}/environments/promote",
	"POST /api/v1/projects/{id}/image-jobs",
	"POST /api/v1/release-groups/{name}/runs",
	"POST /api/v1/release-groups/{name}/runs/{id}/rollback",
	"POST /api/v1/projects/{id}/restore-points/{pointId}/restore",
	"POST /api/v1/clusters/{name}/deployments",
	"POST /api/v1/clusters/{name}/deployments/{app}/rollout/undo",
	"POST /api/v1/apps/{name}/inbox/{id}/deliveries/{delivery}/replay",
	"POST /api/v1/apps/{name}/inbox/{id}/test",
}

// agentGitWriteRoutes write to a connected repository.
var agentGitWriteRoutes = []string{
	"POST /api/v1/git/repos/{owner}/{repo}/commits",
	"POST /api/v1/git/repos/{owner}/{repo}/pulls",
	"POST /api/v1/apps/{name}/iac/export",
}

func agentBudgetDay(now time.Time) string { return now.UTC().Format("2006-01-02") }

func agentActionKind(req agentRequest) string {
	// ref: fe507098d1e9
	switch {
	case req.Method == http.MethodDelete:
		return store.AgentActionDelete
	case slices.Contains(agentDeployRoutes, req.Pattern):
		return store.AgentActionDeploy
	case slices.Contains(agentGitWriteRoutes, req.Pattern):
		return store.AgentActionGitWrite
	}
	return ""
}

func (rt *Router) agentBudgets() (AgentBudgetStore, bool) {
	b, ok := rt.agents.(AgentBudgetStore)
	return b, ok
}

// agentBudgetRefusal counts a linked agent's deploy or delete. Past the day's cap it refuses, or
// holds the request for approval when the agent is set to hold; an approved hold lets one retry through.
func (rt *Router) agentBudgetRefusal(ctx context.Context, rec *store.APIToken, req agentRequest, r *http.Request) (agentBudgetVerdict, error) {
	if held, verdict, err := rt.agentDestructiveHold(ctx, rec, req, r); held || err != nil {
		return verdict, err
	}
	budgets, ok := rt.agentBudgets()
	if rec.AgentID == "" || !ok {
		return agentBudgetVerdict{}, nil
	}
	kind, err := rt.agentRequestKind(ctx, req, r)
	if err != nil {
		return agentBudgetVerdict{}, err
	}
	if kind == "" {
		return agentBudgetVerdict{}, nil
	}
	now := time.Now()
	day := agentBudgetDay(now)
	b, err := budgets.GetAgentBudget(ctx, rec.AgentID, day)
	if err != nil {
		return agentBudgetVerdict{}, fmt.Errorf("api: read agent budget: %w", err)
	}
	if kind == store.AgentActionGitWrite {
		// Repository writes are not counted: an agent set to hold parks every one for a human.
		if b.OnExceed == store.AgentOnExceedHold && rt.deployApprovals != nil {
			return rt.holdOrRelease(ctx, rec, req, r, kind, heldReason(kind, 0))
		}
		return agentBudgetVerdict{}, nil
	}
	limit := b.MaxDeploysPerDay
	if kind == store.AgentActionDelete {
		limit = b.MaxDeletesPerDay
	}
	allowed, err := budgets.ConsumeAgentAction(ctx, rec.AgentID, day, kind, limit)
	if err != nil {
		return agentBudgetVerdict{}, fmt.Errorf("api: count agent action: %w", err)
	}
	if allowed {
		return agentBudgetVerdict{}, nil
	}
	if b.OnExceed == store.AgentOnExceedHold && rt.deployApprovals != nil {
		return rt.holdOrRelease(ctx, rec, req, r, kind, heldReason(kind, limit))
	}
	return agentBudgetVerdict{Reason: fmt.Sprintf("this agent reached its daily cap of %d %ss: its owner can raise the cap or wait until 00:00 UTC", limit, kind)}, nil
}

// errHeldRequestTooLarge means the body is over the API body limit, so it cannot be fingerprinted for a hold.
var errHeldRequestTooLarge = errors.New("api: request too large to hold for approval")

// peekBody reads the whole request body and puts it back for the handler.
func (rt *Router) peekBody(r *http.Request) ([]byte, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	limit := rt.maxBodyBytes(r.Context())
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	// Also after a failure: what was read must reach the next reader.
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(data), r.Body))
	if err != nil {
		return nil, fmt.Errorf("api: read request to hold: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, errHeldRequestTooLarge
	}
	return data, nil
}

// heldRequestHash fingerprints method, path, raw query, body and any IaC compose env, then restores the body for the handler.
func (rt *Router) heldRequestHash(r *http.Request) (string, error) {
	body, err := rt.peekBody(r)
	if err != nil {
		return "", err
	}
	parts := [][]byte{[]byte(r.Method), []byte(r.URL.Path), []byte(r.URL.RawQuery), body}
	// The env an IaC apply sends beside the compose file is not in the body, so a changed env needs a new approval.
	if in, ok := r.Context().Value(iacComposeKey{}).(iacComposeInput); ok {
		env, err := json.Marshal(in.env) // map keys are sorted
		if err != nil {
			return "", fmt.Errorf("api: fingerprint compose env: %w", err)
		}
		parts = append(parts, env)
	}
	h := sha256.New()
	for _, part := range parts {
		_, _ = fmt.Fprintf(h, "%d:", len(part))
		_, _ = h.Write(part)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// holdOrRelease lets an approved hold through once, reuses a pending one, or parks a new one.
func (rt *Router) holdOrRelease(ctx context.Context, rec *store.APIToken, req agentRequest, r *http.Request, kind, reason string) (agentBudgetVerdict, error) {
	if req.beforeHold != nil {
		req.beforeHold()
	}
	hash, err := rt.heldRequestHash(r)
	if errors.Is(err, errHeldRequestTooLarge) {
		return agentBudgetVerdict{Reason: "this request is too large to hold for approval: shrink it or ask the agent's owner to raise the cap"}, nil
	}
	if err != nil {
		return agentBudgetVerdict{}, err
	}
	// An approval covers the state as it was when held; an unreadable state fails closed.
	body, err := rt.peekBody(r)
	if err != nil {
		return agentBudgetVerdict{}, err
	}
	subjects := heldSubjectsOf(req, body)
	state, err := rt.heldStateOf(ctx, req, subjects)
	if errors.Is(err, errHeldStateUnreadable) {
		return agentBudgetVerdict{Reason: err.Error()}, nil
	}
	if err != nil {
		return agentBudgetVerdict{}, err
	}
	reason += holdCoverageNote(state)
	holder := agentHoldKey(rec)
	now := store.FormatAuditTime(time.Now())
	if used, err := rt.deployApprovals.UseApprovedAgentHold(ctx, holder, hash, state, now); err != nil {
		return agentBudgetVerdict{}, err
	} else if used != "" {
		if state != "" {
			rt.guardReleasedWrites(r, req, subjects, state)
		}
		rt.countReleasedAgentAction(ctx, rec, req, kind, used)
		return agentBudgetVerdict{}, nil
	}
	staleID, staleState, err := rt.deployApprovals.RetireStaleAgentHold(ctx, holder, hash, state, now)
	if err != nil {
		return agentBudgetVerdict{}, err
	}
	var moved []string
	if staleID != "" {
		moved = heldStateMoved(staleState, state)
		reason = fmt.Sprintf("%s; the app changed since %s was approved (%s)", reason, staleID, strings.Join(moved, ", "))
		rt.auditSystemEvent(ctx, "agent:"+rec.AgentName, "agent.action.plan_stale", fmt.Sprintf("approval %s retired, moved: %s", staleID, strings.Join(moved, ", ")))
	}
	if pending, found, err := rt.deployApprovals.FindPendingAgentHold(ctx, holder, hash, now); err != nil || found {
		return agentBudgetVerdict{Held: &pending, Moved: moved}, err
	}
	if err := rt.deployApprovals.ExpireStaleAgentHolds(ctx, holder, hash, now); err != nil {
		return agentBudgetVerdict{}, err
	}
	id, err := store.NewDeployApprovalID()
	if err != nil {
		return agentBudgetVerdict{}, fmt.Errorf("api: hold agent action: %w", err)
	}
	human, err := rt.approvalHuman(ctx, store.PrincipalTypeToken, rec.ID)
	if err != nil {
		return agentBudgetVerdict{}, fmt.Errorf("api: hold agent action: resolve requester: %w", err)
	}
	t := time.Now().UTC()
	a := store.DeployApproval{
		ID: id, ServiceName: req.ResourceName, Action: store.DeployApprovalActionAgentHold, Image: kind,
		Status:          store.DeployApprovalStatusPending,
		RequestedByType: store.PrincipalTypeToken, RequestedBy: rec.ID, RequestedByName: rec.Name,
		RequesterUserID: human, RequesterRecorded: true,
		CreatedAt: store.FormatAuditTime(t), ExpiresAt: store.FormatAuditTime(t.Add(rt.effectiveDeployApprovalTTL())),
		Reason:      reason,
		HeldAgentID: holder, HeldMethod: req.Method, HeldPath: heldRequestPath(req, r), HeldRequestHash: hash,
		HeldState: state,
	}
	if err := rt.deployApprovals.SaveDeployApproval(ctx, a); err != nil {
		// A racing identical request won the unique open-hold index: hand back its approval.
		if existing, found, ferr := rt.deployApprovals.FindPendingAgentHold(ctx, holder, hash, now); ferr == nil && found {
			return agentBudgetVerdict{Held: &existing, Moved: moved}, nil
		}
		return agentBudgetVerdict{}, fmt.Errorf("api: hold agent action: %w", err)
	}
	rt.notifyApprovalRequested(ctx, a)
	rt.auditSystemEvent(ctx, "agent:"+rec.AgentName, "agent.action.held", fmt.Sprintf("%s %s held as %s", a.HeldMethod, a.HeldPath, id))
	return agentBudgetVerdict{Held: &a, Moved: moved}, nil
}

func heldReason(kind string, limit int) string {
	if kind == store.AgentActionGitWrite {
		return "this agent writes to a repository only after a person approves"
	}
	return fmt.Sprintf("over the daily cap of %d %ss", limit, kind)
}

// countReleasedAgentAction books a released action against today's usage and audits it with its approval id.
func (rt *Router) countReleasedAgentAction(ctx context.Context, rec *store.APIToken, req agentRequest, kind, approvalID string) {
	if budgets, ok := rt.agentBudgets(); ok && rec.AgentID != "" && (kind == store.AgentActionDeploy || kind == store.AgentActionDelete) {
		if err := budgets.RecordReleasedAgentAction(ctx, rec.AgentID, agentBudgetDay(time.Now()), kind); err != nil {
			rt.logger.Warn("api: count released agent action failed", slog.String("error", err.Error()), slog.String("approval", approvalID))
		}
	}
	rt.auditSystemEvent(ctx, "agent:"+rec.AgentName, "agent.action.consumed", fmt.Sprintf("%s %s ran on approval %s", req.Method, req.Path, approvalID))
}

func agentBudgetResourceFor(b store.AgentBudget, now time.Time) agentBudgetResource {
	next := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day()+1, 0, 0, 0, 0, time.UTC)
	return agentBudgetResource{
		MaxDeploysPerDay: b.MaxDeploysPerDay, MaxDeletesPerDay: b.MaxDeletesPerDay,
		UsedDeploys: b.UsedDeploys, UsedDeletes: b.UsedDeletes,
		Day: agentBudgetDay(now), ResetsAt: next.Format(time.RFC3339), OnExceed: b.OnExceed,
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
	if req.OnExceed != "" && req.OnExceed != store.AgentOnExceedRefuse && req.OnExceed != store.AgentOnExceedHold {
		writeError(w, http.StatusBadRequest, "on_exceed must be refuse or hold")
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
	if req.OnExceed != "" {
		if err := budgets.SetAgentOnExceed(r.Context(), a.ID, req.OnExceed); err != nil {
			rt.internalError(w, "api: set agent on_exceed failed", err)
			return
		}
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

// heldActionResponse is the 202 body an over-cap agent request gets when its agent is set to hold.
type heldActionResponse struct {
	Held       bool   `json:"held"`
	ApprovalID string `json:"approval_id"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}

func newHeldActionResponse(a store.DeployApproval) heldActionResponse {
	return heldActionResponse{
		Held: true, ApprovalID: a.ID, Status: a.Status,
		Message: "not executed (" + a.Reason + "): this request waits for approval; once a person approves " + a.ID + ", send the same request again",
	}
}

var errHoldNeedsPerson = &deployApprovalDecisionError{http.StatusForbidden, "a held agent action can only be decided by a signed in person or a non-agent API token, never by an agent or a chat channel"}

var errHoldNeedsOwner = &deployApprovalDecisionError{http.StatusForbidden, "a held agent action can only be decided by the agent's owner or an admin, signed in"}

// heldDeciderAllowed is the same bar as raising the agent's cap: a signed-in owner or admin, never a token.
func (rt *Router) heldDeciderAllowed(r *http.Request, a store.DeployApproval) bool {
	callerID, session := rt.currentSessionUserID(r)
	if !session {
		return false
	}
	if rt.callerIsAdmin(r) {
		return true
	}
	agent, err := rt.agents.GetAgent(r.Context(), a.HeldAgentID)
	return err == nil && agent.OwnerUserID != "" && agent.OwnerUserID == callerID
}

// checkHoldDecider stops an agent token, or a chat actor, from deciding a held agent action.
func (rt *Router) checkHoldDecider(ctx context.Context, a store.DeployApproval, deciderType, deciderID string) error {
	if a.Action != store.DeployApprovalActionAgentHold {
		return nil
	}
	switch deciderType {
	case store.PrincipalTypeUser:
		return nil
	case store.PrincipalTypeToken:
		rec, err := rt.tokens.GetAPITokenByID(ctx, deciderID)
		if err != nil {
			return fmt.Errorf("api: resolve hold decider: %w", err)
		}
		if rec.AgentName != "" || rec.AgentID != "" {
			return errHoldNeedsPerson
		}
		return nil
	}
	return errHoldNeedsPerson
}

// applyHeldAgentApproval releases a hold: nothing runs here, the agent's retry of the same request is let through once.
func (rt *Router) applyHeldAgentApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	if err := rt.checkHeldStateForApproval(ctx, a); err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	rt.auditSystemEvent(ctx, "agent:"+a.RequestedByName, "agent.action.approved", fmt.Sprintf("%s %s released by %s (%s)", a.HeldMethod, a.HeldPath, a.ApprovedByName, a.ID))
	return deployApprovalDecisionResponse{}, nil
}
