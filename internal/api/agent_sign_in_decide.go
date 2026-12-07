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

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditAgentSignInApproved = "agent.sign_in.approved"
	auditAgentSignInDenied   = "agent.sign_in.denied"

	agentSignInMissSpan = time.Hour

	msgAgentSignInNoCode     = "no waiting AI agent sign-in request has this code"
	msgAgentSignInAdminsOnly = "only an administrator may approve AI agent sign-in on this instance"
)

// agentSignInRequestResource is one waiting request as an approver sees it. Codes are never returned.
type agentSignInRequestResource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ClientKind  string `json:"client_kind"`
	Description string `json:"description,omitempty"`
	// RequestedAbilities is the agent's own hint; the approver chooses the grant.
	RequestedAbilities []string  `json:"requested_abilities"`
	RequesterIP        string    `json:"requester_ip"`
	UserAgent          string    `json:"user_agent"`
	IPMismatch         bool      `json:"ip_mismatch"`
	CreatedAt          time.Time `json:"created_at"`
	ExpiresAt          time.Time `json:"expires_at"`
}

// agentSignInReviewResponse adds what this approver may grant to one request.
type agentSignInReviewResponse struct {
	Request agentSignInRequestResource `json:"request"`
	// GrantableAbilities are the agent abilities the approver holds and may hand on.
	GrantableAbilities []string `json:"grantable_abilities"`
	DefaultDays        int      `json:"default_days"`
	MaxDays            int      `json:"max_days"`
}

type agentSignInDecideRequest struct {
	Abilities     []string `json:"abilities,omitempty"`
	ExpiresInDays int      `json:"expires_in_days,omitempty"`
}

func toAgentSignInResource(req store.AgentSignInRequest, viewerIP string) agentSignInRequestResource {
	// ref: 990642ebf752
	return agentSignInRequestResource{
		ID: req.ID, Name: req.Name, ClientKind: req.ClientKind, Description: req.Description,
		RequestedAbilities: nonNilStrings(req.RequestedAbilities), RequesterIP: req.IP, UserAgent: req.UserAgent,
		IPMismatch: req.IP != "" && agentSignInIPKey(req.IP) != agentSignInIPKey(viewerIP),
		CreatedAt:  req.CreatedAt, ExpiresAt: req.ExpiresAt,
	}
}

// agentApproverMisses counts unknown codes per person, so an approver session cannot be used to guess codes.
func (rt *Router) agentApproverMisses() *apiRateLimiter {
	rt.agentSignIn.missesOnce.Do(func() {
		l := newWindowRateLimiter(rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeyAgentSignInApproverMisses), agentSignInMissSpan)
		l.source = func() int {
			return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeyAgentSignInApproverMisses)
		}
		rt.agentSignIn.misses = l
	})
	return rt.agentSignIn.misses
}

// agentSignInApprover returns the signed-in human who may review requests, or writes the refusal.
// Only a real session counts: tokens, agents and pinned sessions never reach here through requireAuth.
func (rt *Router) agentSignInApprover(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	ctx := r.Context()
	if !rt.agentSignInEnabled(ctx) {
		writeError(w, http.StatusForbidden, msgAgentSignInOff)
		return nil, false
	}
	uid, ok := rt.currentSessionUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return nil, false
	}
	user, err := rt.auth.GetUserByID(ctx, uid)
	if err != nil {
		rt.internalError(w, "api: agent sign-in: load approver failed", err)
		return nil, false
	}
	if !rt.agentApproverAllowed(ctx, user) {
		writeError(w, http.StatusForbidden, msgAgentSignInAdminsOnly)
		return nil, false
	}
	return user, true
}

// agentApproverAllowed applies the live approvers setting to user. It runs again at redeem, so a
// tightened setting also stops approvals already given.
func (rt *Router) agentApproverAllowed(ctx context.Context, user *store.User) bool {
	who, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentSignInApprovers)
	if err != nil {
		rt.logger.Warn("api: agent sign-in approvers setting unreadable, admins only", slog.String("error", err.Error()))
		who = runtimesettings.AgentSignInApproversAdmins
	}
	return who == runtimesettings.AgentSignInApproversAny || hasAbility(rt.clampToOwnerAbilities(ctx, user.ID, user.Abilities), AbilityRoot)
}

// agentSignInCodePrefix is the review route whose next segment is a user code.
const agentSignInCodePrefix = "/api/v1/agents/sign-in/requests/"

// redactAgentSignInCode drops the user code from a review path, so logs and audit rows never hold one.
func redactAgentSignInCode(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, agentSignInCodePrefix)
	if !ok || rest == "" {
		return path, false
	}
	_, tail, found := strings.Cut(rest, "/")
	if found {
		tail = "/" + tail
	}
	return agentSignInCodePrefix + "redacted" + tail, true
}

// agentSignInByCode finds the open request a typed code names. Unknown, lapsed and decided codes all count as
// a miss for this approver and answer 404 alike.
func (rt *Router) agentSignInByCode(w http.ResponseWriter, r *http.Request, approverID string) (*store.AgentSignInRequest, bool) {
	misses := rt.agentApproverMisses()
	key := "agent-approver:" + approverID
	// Charge up front and refund a hit, so parallel guesses cannot all pass one check.
	if ok, retry := misses.allow(key); !ok {
		writeRateLimited(w, retry)
		return nil, false
	}
	hash, err := rt.agentUserCodeHash(normalizeAgentUserCode(r.PathValue("user_code")))
	if err != nil {
		misses.refund(key)
		rt.internalError(w, "api: agent sign-in: hash user code failed", err)
		return nil, false
	}
	req, err := rt.agents.AgentSignInByUserCodeHash(r.Context(), hash)
	if err != nil && !errors.Is(err, store.ErrAgentSignInNotFound) {
		misses.refund(key)
		rt.internalError(w, "api: agent sign-in: load request failed", err)
		return nil, false
	}
	if err != nil || req.Status != store.AgentSignInPending || !req.ExpiresAt.After(time.Now()) {
		writeError(w, http.StatusNotFound, msgAgentSignInNoCode)
		return nil, false
	}
	misses.refund(key)
	return req, true
}

// agentGrantable is what this approver may hand to an agent right now.
func (rt *Router) agentGrantable(ctx context.Context, approver *store.User) []string {
	held := rt.clampToOwnerAbilities(ctx, approver.ID, approver.Abilities)
	out := []string{}
	for _, a := range agentGrantableAbilities {
		if hasAbility(held, a) {
			out = append(out, a)
		}
	}
	return out
}

// handleListAgentSignIns handles GET /api/v1/agents/sign-in/requests. Codes are not listed: the approver must
// get the code from the agent, so a request cannot be approved from this list alone.
func (rt *Router) handleListAgentSignIns(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.agentSignInApprover(w, r); !ok {
		return
	}
	pending, err := rt.agents.ListPendingAgentSignIns(r.Context(), time.Now())
	if err != nil {
		rt.internalError(w, "api: list agent sign-in requests failed", err)
		return
	}
	viewer := clientIP(r)
	out := make([]agentSignInRequestResource, 0, len(pending))
	for _, p := range pending {
		out = append(out, toAgentSignInResource(p, viewer))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetAgentSignIn handles GET /api/v1/agents/sign-in/requests/{user_code}.
func (rt *Router) handleGetAgentSignIn(w http.ResponseWriter, r *http.Request) {
	approver, ok := rt.agentSignInApprover(w, r)
	if !ok {
		return
	}
	req, ok := rt.agentSignInByCode(w, r, approver.ID)
	if !ok {
		return
	}
	def, maxDays := rt.agentLifetimeDays(r.Context())
	writeJSON(w, http.StatusOK, agentSignInReviewResponse{
		Request: toAgentSignInResource(*req, clientIP(r)), GrantableAbilities: rt.agentGrantable(r.Context(), approver),
		DefaultDays: def, MaxDays: maxDays,
	})
}

// handleApproveAgentSignIn handles POST /api/v1/agents/sign-in/requests/{user_code}/approve.
func (rt *Router) handleApproveAgentSignIn(w http.ResponseWriter, r *http.Request) {
	rt.decideAgentSignIn(w, r, true)
}

// handleDenyAgentSignIn handles POST /api/v1/agents/sign-in/requests/{user_code}/deny.
func (rt *Router) handleDenyAgentSignIn(w http.ResponseWriter, r *http.Request) {
	rt.decideAgentSignIn(w, r, false)
}

func (rt *Router) decideAgentSignIn(w http.ResponseWriter, r *http.Request, approve bool) {
	var body agentSignInDecideRequest
	if r.ContentLength != 0 && !decodeReqLimit(w, r, &body, agentSignInBodyLimit) {
		return
	}
	approver, ok := rt.agentSignInApprover(w, r)
	if !ok {
		return
	}
	if approve && rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	ctx := r.Context()
	d := store.AgentSignInDecision{Approve: approve, DecidedBy: approver.ID}
	if approve {
		grant, days, msg, status := rt.agentSignInGrant(ctx, approver, body)
		if msg != "" {
			writeError(w, status, msg)
			return
		}
		d.GrantedAbilities, d.LifetimeDays = grant, days
	}
	req, ok := rt.agentSignInByCode(w, r, approver.ID)
	if !ok {
		return
	}
	action, detail := auditAgentSignInDenied, map[string]string{"request_id": req.ID, "requested_name": req.Name}
	if approve {
		action = auditAgentSignInApproved
		detail["abilities"] = strings.Join(d.GrantedAbilities, ",")
		detail["lifetime_days"] = fmt.Sprint(d.LifetimeDays)
	}
	// The audit row is written first: a decision that cannot be recorded is not made.
	actorType, actorID, actorName, _ := rt.currentActor(r)
	if err := rt.auditAgentSignIn(r, action, http.StatusNoContent, store.AuditEntry{
		ActorType: actorType, ActorID: actorID, ActorName: actorName,
	}, detail); err != nil {
		rt.internalError(w, "api: agent sign-in: audit decision failed", err)
		return
	}
	err := rt.agents.DecideAgentSignIn(ctx, req.ID, d, time.Now())
	if errors.Is(err, store.ErrAgentSignInState) {
		writeError(w, http.StatusNotFound, msgAgentSignInNoCode)
		return
	}
	if err != nil {
		rt.internalError(w, "api: agent sign-in: save decision failed", err, slog.String("request_id", req.ID))
		return
	}
	rt.NoteInboxChange()
	w.WriteHeader(http.StatusNoContent)
}

// agentSignInGrant checks a requested grant against what the approver holds. An empty ability list grants read.
func (rt *Router) agentSignInGrant(ctx context.Context, approver *store.User, body agentSignInDecideRequest) (grant []string, days int, msg string, status int) {
	held := rt.agentGrantable(ctx, approver)
	grant = body.Abilities
	if len(grant) == 0 {
		grant = []string{AbilityRead}
	}
	for _, a := range grant {
		if !slices.Contains(agentGrantableAbilities, a) {
			return nil, 0, "an agent ability must be one of " + strings.Join(agentGrantableAbilities, ", "), http.StatusBadRequest
		}
		if !slices.Contains(held, a) {
			return nil, 0, "you cannot grant an ability you do not hold: " + a, http.StatusForbidden
		}
	}
	def, maxDays := rt.agentLifetimeDays(ctx)
	days = body.ExpiresInDays
	if days == 0 {
		days = def
	}
	if days < 1 || days > maxDays {
		return nil, 0, fmt.Sprintf("expires_in_days must be from 1 to %d", maxDays), http.StatusBadRequest
	}
	return slices.Compact(slices.Sorted(slices.Values(grant))), days, "", 0
}
