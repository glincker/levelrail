package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AgentStore is the store surface for AI agent identities.
type AgentStore interface {
	SaveAgent(ctx context.Context, a store.Agent) error
	GetAgent(ctx context.Context, id string) (*store.Agent, error)
	AgentForToken(ctx context.Context, tokenID string) (*store.Agent, error)
	ListAgents(ctx context.Context, ownerUserID string) ([]store.Agent, error)
	LinkAgentToken(ctx context.Context, tokenID, agentID string) error
	AgentTokenIDs(ctx context.Context) (map[string]string, error)
	SetAgentStatus(ctx context.Context, id, status, actor string) error
	ResumeAgent(ctx context.Context, id string, byAdmin bool) error
	RevokeAllAgents(ctx context.Context, actor string) error
	SetAgentPassApps(ctx context.Context, agentID string, apps []string) error
	AgentPassApps(ctx context.Context, agentID string) ([]string, error)
	SetAgentProductionApproval(ctx context.Context, id, approver string) error
	TouchAgent(ctx context.Context, id string) error
	AgentSignInStore
}

// agentClientKinds are self declared and never verified.
var agentClientKinds = []string{"claude-code", "codex", "cursor", "grok", "vscode", "windsurf", "other"}

// Audit actions for the agent lifecycle.
const (
	auditAgentCreated            = "agent.created"
	auditAgentTokenIssued        = "agent.token.issued"
	auditAgentSuspended          = "agent.suspended"
	auditAgentResumed            = "agent.resumed"
	auditAgentRevoked            = "agent.revoked"
	auditAgentProductionApproved = "agent.production.approved"
	auditAgentProductionRemoved  = "agent.production.removed"
)

type agentResource struct {
	ID                   string     `json:"id"`
	OwnerUserID          string     `json:"owner_user_id"`
	Name                 string     `json:"name"`
	ClientKind           string     `json:"client_kind"`
	ClientVerified       bool       `json:"client_verified"`
	Description          string     `json:"description,omitempty"`
	Status               string     `json:"status"`
	Abilities            []string   `json:"abilities"`
	EffectiveAbilities   []string   `json:"effective_abilities"`
	ProductionRequested  bool       `json:"production_requested"`
	ProductionApprovedBy string     `json:"production_approved_by,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	ExpiresAt            time.Time  `json:"expires_at"`
	LastActiveAt         *time.Time `json:"last_active_at,omitempty"`
	RevokedAt            *time.Time `json:"revoked_at,omitempty"`
	// Apps is the task pass list; empty means writes are not limited by app.
	Apps []string `json:"apps,omitempty"`
}

// unenrolledAgentToken flags a labelled token that has no agent record.
type unenrolledAgentToken struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AgentName string `json:"agent_name"`
}

type agentListResponse struct {
	Agents           []agentResource        `json:"agents"`
	UnenrolledTokens []unenrolledAgentToken `json:"unenrolled_tokens"`
}

type createAgentRequest struct {
	Name          string   `json:"name"`
	ClientKind    string   `json:"client_kind"`
	Description   string   `json:"description,omitempty"`
	Abilities     []string `json:"abilities,omitempty"`
	ExpiresInDays int      `json:"expires_in_days,omitempty"`
	// Production asks for production reach, which a second admin must approve.
	Production bool `json:"production,omitempty"`
	// ExpiresInHours and Apps make a task pass: a shorter life, and writes to these apps only.
	ExpiresInHours int      `json:"expires_in_hours,omitempty"`
	Apps           []string `json:"apps,omitempty"`
}

type agentTokenResponse struct {
	Agent agentResource `json:"agent"`
	// Token is the plaintext credential, shown only in this response.
	Token string `json:"token"`
}

type agentProductionRequest struct {
	Approved bool `json:"approved"`
}

func (rt *Router) agentLifetimeDays(ctx context.Context) (def, maxDays int) {
	// ref: 813d35617b84
	def, maxDays = 30, 90
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(ctx, runtimesettings.KeyAgentIdentityMaxDays); n > 0 {
			maxDays = min(n, maxDays)
		}
		if n := rt.runtimeSettings.Int(ctx, runtimesettings.KeyAgentIdentityDefaultDays); n > 0 {
			def = n
		}
	}
	return min(def, maxDays), maxDays
}

func (rt *Router) toAgentResource(ctx context.Context, a store.Agent) (agentResource, error) {
	status := a.Status
	if status != store.AgentStatusRevoked && !a.ExpiresAt.After(time.Now()) {
		status = "expired"
	}
	effective := []string{}
	if status == store.AgentStatusActive {
		owner, err := rt.auth.GetUserByID(ctx, a.OwnerUserID)
		if err != nil && !errors.Is(err, store.ErrUserNotFound) {
			return agentResource{}, fmt.Errorf("api: load agent owner: %w", err)
		}
		if err == nil {
			held := rt.clampToOwnerAbilities(ctx, a.OwnerUserID, a.Abilities)
			effective = capAgentAbilities(held, a.Abilities, owner.Abilities)
		}
	}
	apps, err := rt.agentPassApps(ctx, a.ID)
	if err != nil {
		return agentResource{}, err
	}
	return agentResource{
		Apps: apps, ID: a.ID, OwnerUserID: a.OwnerUserID, Name: a.Name, ClientKind: a.ClientKind, Description: a.Description,
		Status: status, Abilities: nonNilStrings(a.Abilities), EffectiveAbilities: effective,
		ProductionRequested: a.ProductionRequested, ProductionApprovedBy: a.ProductionApprovedBy,
		CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, LastActiveAt: a.LastActiveAt, RevokedAt: a.RevokedAt,
	}, nil
}

func (rt *Router) auditAgent(r *http.Request, action string, a store.Agent, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: generate agent audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]string{"agent_id": a.ID})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityWrite,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, AgentName: a.Name, OnBehalfOf: "user:" + a.OwnerUserID, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save agent audit entry failed", slog.String("error", err.Error()))
		return
	}
	rt.emitAuditEvent(entry)
}

// loadAgentFor returns the path agent when the session caller owns it or is an admin; others see a 404.
func (rt *Router) loadAgentFor(w http.ResponseWriter, r *http.Request) (*store.Agent, bool) {
	a, err := rt.agents.GetAgent(r.Context(), r.PathValue("id"))
	if err == nil {
		callerID, session := rt.currentSessionUserID(r)
		if (session && callerID == a.OwnerUserID) || rt.callerIsAdmin(r) {
			return a, true
		}
		err = store.ErrAgentNotFound
	}
	if errors.Is(err, store.ErrAgentNotFound) {
		writeError(w, http.StatusNotFound, "agent not found")
		return nil, false
	}
	rt.internalError(w, "api: load agent failed", err)
	return nil, false
}

func (rt *Router) writeAgent(w http.ResponseWriter, r *http.Request, id string) {
	a, err := rt.agents.GetAgent(r.Context(), id)
	if err == nil {
		var res agentResource
		if res, err = rt.toAgentResource(r.Context(), *a); err == nil {
			writeJSON(w, http.StatusOK, res)
			return
		}
	}
	rt.internalError(w, "api: read agent failed", err)
}

// handleCreateAgent handles POST /api/v1/agents. Session only: the owner creating an agent is its approval.
func (rt *Router) handleCreateAgent(w http.ResponseWriter, r *http.Request) {
	var req createAgentRequest
	// A misspelled limit must fail, not create a wider agent.
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	label, err := validateAgentIdentity(&agentIdentity{Name: req.Name, Description: req.Description})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.EqualFold(label.Name, AIAssistantAgentName) {
		writeError(w, http.StatusBadRequest, "that name is reserved")
		return
	}
	if !slices.Contains(agentClientKinds, req.ClientKind) {
		writeError(w, http.StatusBadRequest, "client_kind must be one of "+strings.Join(agentClientKinds, ", "))
		return
	}
	ownerID, ok := rt.currentSessionUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	held, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: create agent: caller abilities failed", err)
		return
	}
	if len(req.Abilities) == 0 {
		req.Abilities = []string{AbilityRead}
	}
	for _, a := range req.Abilities {
		if !slices.Contains(agentGrantableAbilities, a) {
			writeError(w, http.StatusBadRequest, "an agent ability must be one of "+strings.Join(agentGrantableAbilities, ", "))
			return
		}
		if !hasAbility(held, a) {
			writeError(w, http.StatusForbidden, "you cannot grant an ability you do not hold: "+a)
			return
		}
	}
	def, maxDays := rt.agentLifetimeDays(r.Context())
	life, err := agentLifetime(req.ExpiresInDays, req.ExpiresInHours, def, maxDays)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := newAgentID()
	if err != nil {
		rt.internalError(w, "api: create agent: generate id failed", err)
		return
	}
	a := newAgentRecord(id, ownerID, label, req.ClientKind, req.Abilities, def)
	a.ExpiresAt = a.CreatedAt.Add(life)
	a.ProductionRequested = req.Production
	// Saved before the agent, so a failure never leaves an agent wider than asked.
	if !rt.saveAgentPass(w, r, a.ID, req.Apps) {
		return
	}
	if err := rt.agents.SaveAgent(r.Context(), a); err != nil {
		rt.internalError(w, "api: create agent failed", err)
		return
	}
	rt.auditAgent(r, auditAgentCreated, a, http.StatusCreated)
	rt.issueAgentToken(w, r, a, http.StatusCreated)
}

func newAgentID() (string, error) {
	id, err := randomTokenID()
	if err != nil {
		return "", err
	}
	return "agt_" + strings.TrimPrefix(id, "tok_"), nil
}

// newAgentRecord builds an active, non production agent; callers vet the label, kind, abilities and lifetime first.
func newAgentRecord(id, ownerID string, label agentIdentity, clientKind string, abilities []string, days int) store.Agent {
	now := time.Now().UTC()
	return store.Agent{
		ID: id, OwnerUserID: ownerID, Name: label.Name, Description: label.Description,
		ClientKind: clientKind, Status: store.AgentStatusActive, Abilities: slices.Compact(slices.Sorted(slices.Values(abilities))),
		CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour),
	}
}

// mintAgentToken mints a token linked to a and returns its plaintext and row id, only after the link is stored.
func (rt *Router) mintAgentToken(ctx context.Context, a store.Agent) (raw, tokenID string, err error) {
	legacyID, err := randomTokenID()
	if err != nil {
		return "", "", fmt.Errorf("generate id: %w", err)
	}
	// Linked before the token exists, so it is never usable as an unlinked token.
	if err := rt.agents.LinkAgentToken(ctx, legacyID, a.ID); err != nil {
		return "", "", fmt.Errorf("link: %w", err)
	}
	expires := a.ExpiresAt
	raw, rec, err := rt.authLib.tokens.MintToken(ctx, authengine.MintInput{
		OwnerLegacyID: a.OwnerUserID, Name: "agent: " + a.Name, Abilities: a.Abilities, ExpiresAt: &expires, AgentName: a.Name,
	})
	if err != nil {
		return "", "", fmt.Errorf("mint: %w", err)
	}
	err = rt.tokens.SaveAPIToken(ctx, store.APIToken{
		ID: legacyID, Name: rec.Name, TokenHash: rec.HashHex, Abilities: a.Abilities, CreatedAt: rec.CreatedAt,
		ExpiresAt: &expires, AgentName: a.Name, AgentDescription: a.Description, OwnerUserID: a.OwnerUserID,
	})
	if err == nil {
		err = rt.authLib.tokens.LinkToken(ctx, legacyID, rec.EngineID)
	}
	if err != nil {
		if rerr := rt.authLib.tokens.RevokeToken(ctx, rec.EngineID); rerr != nil {
			rt.logger.Error("api: agent token: revoke after failed save", slog.String("token_id", legacyID), slog.String("error", rerr.Error()))
		}
		return "", "", fmt.Errorf("save: %w", err)
	}
	rt.mailAccountChange(ctx, a.OwnerUserID, accountEventTokenCreated)
	return raw, legacyID, nil
}

// issueAgentToken mints a token for a and writes it as the response.
func (rt *Router) issueAgentToken(w http.ResponseWriter, r *http.Request, a store.Agent, status int) {
	ctx := r.Context()
	raw, _, err := rt.mintAgentToken(ctx, a)
	if err != nil {
		rt.internalError(w, "api: agent token failed", err)
		return
	}
	res, err := rt.toAgentResource(ctx, a)
	if err != nil {
		rt.internalError(w, "api: agent token: read agent failed", err)
		return
	}
	rt.auditAgent(r, auditAgentTokenIssued, a, status)
	writeJSON(w, status, agentTokenResponse{Agent: res, Token: raw})
}

// revokeAgentTokenRows revokes every token linked to agentID.
func (rt *Router) revokeAgentTokenRows(ctx context.Context, agentID string) error {
	links, err := rt.agents.AgentTokenIDs(ctx)
	if err != nil {
		return err
	}
	for tokenID, owner := range links {
		if owner != agentID {
			continue
		}
		if err := rt.libraryRevokeToken(ctx, tokenID); err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
			return fmt.Errorf("api: revoke agent token %q: %w", tokenID, err)
		}
	}
	return nil
}

// handleListAgents lists registered agents: your own, or all of them for an admin.
func (rt *Router) handleListAgents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	callerID, _ := rt.currentSessionUserID(r)
	owner := callerID
	if rt.callerIsAdmin(r) {
		owner = ""
	}
	agents, err := rt.agents.ListAgents(ctx, owner)
	if err != nil {
		rt.internalError(w, "api: list agents failed", err)
		return
	}
	out := agentListResponse{Agents: []agentResource{}, UnenrolledTokens: []unenrolledAgentToken{}}
	for _, a := range agents {
		res, err := rt.toAgentResource(ctx, a)
		if err != nil {
			rt.internalError(w, "api: list agents failed", err)
			return
		}
		out.Agents = append(out.Agents, res)
	}
	links, err := rt.agents.AgentTokenIDs(ctx)
	if err != nil {
		rt.internalError(w, "api: list agents: token links failed", err)
		return
	}
	tokens, err := rt.libraryListTokens(ctx, callerID, owner == "")
	if err != nil {
		rt.internalError(w, "api: list agents: tokens failed", err)
		return
	}
	for _, t := range tokens {
		if t.Agent == nil || t.Status != "active" || links[t.ID] != "" || t.Agent.Name == AIAssistantAgentName {
			continue
		}
		out.UnenrolledTokens = append(out.UnenrolledTokens, unenrolledAgentToken{ID: t.ID, Name: t.Name, AgentName: t.Agent.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetAgent handles GET /api/v1/agents/{id}.
func (rt *Router) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	if a, ok := rt.loadAgentFor(w, r); ok {
		rt.writeAgent(w, r, a.ID)
	}
}

// handleGetOwnAgent handles GET /api/v1/agents/me for the calling agent token.
func (rt *Router) handleGetOwnAgent(w http.ResponseWriter, r *http.Request) {
	var rec *store.APIToken
	if raw, ok := bearerToken(r); ok {
		found, err := rt.lookupBearerToken(r.Context(), raw)
		if err != nil {
			rt.internalError(w, "api: own agent lookup failed", err)
			return
		}
		rec = found
	}
	if rec == nil || rec.AgentID == "" {
		writeError(w, http.StatusNotFound, "this caller is not an agent")
		return
	}
	rt.writeAgent(w, r, rec.AgentID)
}

// handleIssueAgentToken handles POST /api/v1/agents/{id}/token: owner only, replacing earlier tokens.
func (rt *Router) handleIssueAgentToken(w http.ResponseWriter, r *http.Request) {
	a, ok := rt.loadAgentFor(w, r)
	if !ok {
		return
	}
	if callerID, _ := rt.currentSessionUserID(r); callerID != a.OwnerUserID {
		writeError(w, http.StatusForbidden, "only the owner can issue a token for an agent")
		return
	}
	if a.Status != store.AgentStatusActive || !a.ExpiresAt.After(time.Now()) {
		writeError(w, http.StatusConflict, "agent is not active")
		return
	}
	if err := rt.revokeAgentTokenRows(r.Context(), a.ID); err != nil {
		rt.internalError(w, "api: replace agent token failed", err)
		return
	}
	rt.issueAgentToken(w, r, *a, http.StatusCreated)
}

func (rt *Router) changeAgentStatus(w http.ResponseWriter, r *http.Request, status, action string) {
	a, ok := rt.loadAgentFor(w, r)
	if !ok {
		return
	}
	callerID, _ := rt.currentSessionUserID(r)
	resume := status == store.AgentStatusActive
	adminHeld := a.Status == store.AgentStatusSuspended && a.SuspendedBy != a.OwnerUserID
	if resume && adminHeld && !rt.callerIsAdmin(r) {
		writeError(w, http.StatusForbidden, "an administrator suspended this agent, so only an administrator can resume it")
		return
	}
	if resume && !adminHeld && callerID != a.OwnerUserID {
		writeError(w, http.StatusForbidden, "only the owner can resume an agent")
		return
	}
	if a.Status == store.AgentStatusRevoked && status != store.AgentStatusRevoked {
		writeError(w, http.StatusConflict, "a revoked agent cannot be changed")
		return
	}
	if a.Status != store.AgentStatusRevoked {
		var err error
		if resume {
			err = rt.agents.ResumeAgent(r.Context(), a.ID, rt.callerIsAdmin(r))
		} else {
			err = rt.agents.SetAgentStatus(r.Context(), a.ID, status, callerID)
		}
		if errors.Is(err, store.ErrAgentNotFound) {
			writeError(w, http.StatusConflict, "the agent changed, reload and try again")
			return
		}
		if err != nil {
			rt.internalError(w, "api: set agent status failed", err)
			return
		}
	}
	if status == store.AgentStatusRevoked {
		// The status alone already refuses the tokens; this makes the token list agree.
		if err := rt.revokeAgentTokenRows(r.Context(), a.ID); err != nil {
			rt.internalError(w, "api: revoke agent tokens failed", err)
			return
		}
	}
	rt.auditAgent(r, action, *a, http.StatusOK)
	rt.writeAgent(w, r, a.ID)
}

// handleSuspendAgent handles POST /api/v1/agents/{id}/suspend.
func (rt *Router) handleSuspendAgent(w http.ResponseWriter, r *http.Request) {
	rt.changeAgentStatus(w, r, store.AgentStatusSuspended, auditAgentSuspended)
}

// handleResumeAgent handles POST /api/v1/agents/{id}/resume.
func (rt *Router) handleResumeAgent(w http.ResponseWriter, r *http.Request) {
	rt.changeAgentStatus(w, r, store.AgentStatusActive, auditAgentResumed)
}

// handleRevokeAgent handles POST /api/v1/agents/{id}/revoke.
func (rt *Router) handleRevokeAgent(w http.ResponseWriter, r *http.Request) {
	rt.changeAgentStatus(w, r, store.AgentStatusRevoked, auditAgentRevoked)
}

// handleAgentProduction handles POST /api/v1/agents/{id}/production. Approval needs an admin other than the owner.
func (rt *Router) handleAgentProduction(w http.ResponseWriter, r *http.Request) {
	var req agentProductionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	a, ok := rt.loadAgentFor(w, r)
	if !ok {
		return
	}
	callerID, _ := rt.currentSessionUserID(r)
	approver, action := "", auditAgentProductionRemoved
	if req.Approved {
		if !rt.callerIsAdmin(r) || callerID == "" || callerID == a.OwnerUserID {
			writeError(w, http.StatusForbidden, "production reach must be approved by an admin other than the agent's owner")
			return
		}
		if !a.ProductionRequested || a.Status != store.AgentStatusActive {
			writeError(w, http.StatusConflict, "agent is not active or did not request production reach")
			return
		}
		approver, action = callerID, auditAgentProductionApproved
	}
	if err := rt.agents.SetAgentProductionApproval(r.Context(), a.ID, approver); err != nil {
		rt.internalError(w, "api: set agent production approval failed", err)
		return
	}
	rt.auditAgent(r, action, *a, http.StatusOK)
	rt.writeAgent(w, r, a.ID)
}
