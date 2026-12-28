package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// auditActorSession is the audit actor type for a cookie-session caller.
const auditActorSession = "session"

// tokenResource is the wire shape for a token in list responses: never
// the token secret itself (that's returned exactly once, by
// handleCreateToken's response, and never again), only enough for an
// operator to recognize and manage it.
type tokenResource struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Abilities  []string   `json:"abilities"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	// RevokesAt is set while a rotated token is still valid for its grace period.
	RevokesAt *time.Time `json:"revokes_at,omitempty"`
	// Agent is set when the token was issued to an AI agent.
	Agent *agentIdentity `json:"agent,omitempty"`
	// Scope is set when the token is limited to one team.
	Scope *tokenScopeResource `json:"scope,omitempty"`
	// Status is active, expired or revoked, computed on the server from revoked_at and expires_at.
	Status string `json:"status"`
	// Access is read_only when no ability or attached policy can change anything, else can_change.
	Access string `json:"access"`
	// InstanceID is the server the token is bound to; LastIP is where it was last seen.
	InstanceID string `json:"instance_id,omitempty"`
	LastIP     string `json:"last_ip,omitempty"`
	// ClientOS, ClientArch and ClientVersion are what the CLI using the token last reported.
	ClientOS      string `json:"client_os,omitempty"`
	ClientArch    string `json:"client_arch,omitempty"`
	ClientVersion string `json:"client_version,omitempty"`
	// AllowedNetworks limits where the token may be used from; omitted means any address.
	AllowedNetworks []string `json:"allowed_networks,omitempty"`
	// ConfirmDestructive makes destructive agent tools need a person's yes in the client.
	ConfirmDestructive bool `json:"confirm_destructive,omitempty"`
	// DevFixture is true for a token seeded from the dev fixtures file in
	// this dev-mode process. It is never set (omitted) in a release build.
	DevFixture bool `json:"dev_fixture,omitempty"`
	// OwnerUserID is internal: it tells platform-minted tokens (no owner) from human ones.
	OwnerUserID string `json:"-"`
}

func toTokenResource(t store.APIToken) tokenResource {
	var agent *agentIdentity
	if t.AgentName != "" {
		agent = &agentIdentity{Name: t.AgentName, Description: t.AgentDescription}
	}
	return tokenResource{
		Agent:       agent,
		ID:          t.ID,
		Name:        t.Name,
		Abilities:   t.Abilities,
		Access:      tokenAccess(t.Abilities),
		Status:      tokenStatus(t, time.Now()),
		CreatedAt:   t.CreatedAt,
		LastUsedAt:  t.LastUsedAt,
		ExpiresAt:   t.ExpiresAt,
		RevokedAt:   t.RevokedAt,
		DevFixture:  isDevFixtureToken(t),
		OwnerUserID: t.OwnerUserID,
	}
}

type createTokenRequest struct {
	Name      string   `json:"name"`
	Abilities []string `json:"abilities"`
	// ExpiresInDays omitted or 0 applies defaultTokenLifetimeDays; a token
	// that never expires needs NoExpiry from a root caller.
	ExpiresInDays int  `json:"expires_in_days,omitempty"`
	NoExpiry      bool `json:"no_expiry,omitempty"`
	// TTL is a short lifetime such as "15m", capped by tokens.max_ttl and
	// exclusive with expires_in_days and no_expiry.
	TTL string `json:"ttl,omitempty"`
	// Agent optionally labels the token as issued to an AI agent.
	Agent *agentIdentity `json:"agent,omitempty"`
	// AllowChanges opts a token with no explicit abilities into read and write
	// instead of the read-only default.
	AllowChanges bool `json:"allow_changes,omitempty"`
	// AllowedNetworks optionally limits the token to these CIDRs or addresses.
	AllowedNetworks []string `json:"allowed_networks,omitempty"`
	tokenScopeRequest
}

type createTokenResponse struct {
	tokenResource
	// Token is the plaintext credential, present only in this one
	// response, GitHub PAT convention: shown once, never recoverable
	// again.
	Token string `json:"token"`
}

// handleCreateToken handles POST /api/v1/auth/tokens. Session-only (see
// router.go's registration comment): a token can never mint another
// token on its own behalf.
func (rt *Router) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req createTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name, nameOK := cleanNameInput(w, "name", req.Name)
	if !nameOK {
		return
	}
	req.Name = name
	networks, nerr := normalizeTokenNetworks(req.AllowedNetworks)
	if nerr != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeInvalidNetworks, nerr.Error())
		return
	}
	req.AllowedNetworks = networks
	defaulted := len(req.Abilities) == 0
	if defaulted {
		req.Abilities = rt.defaultTokenAbilities(r.Context(), req.AllowChanges)
	} else if req.AllowChanges {
		writeError(w, http.StatusBadRequest, "allow_changes only applies when abilities is omitted")
		return
	}
	if err := validateTokenAbilities(req.Abilities); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ExpiresInDays < 0 {
		writeError(w, http.StatusBadRequest, "expires_in_days must not be negative")
		return
	}
	ttl, ttlOK := rt.parseTokenTTL(w, r, req)
	if !ttlOK {
		return
	}
	if ttl > 0 && !req.NoExpiry {
		req.ExpiresInDays = int((ttl + hygieneDay - 1) / hygieneDay)
	}
	if msg := signInApproveTokenProblem(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.NoExpiry && req.ExpiresInDays > 0 {
		writeError(w, http.StatusBadRequest, "no_expiry and expires_in_days are mutually exclusive")
		return
	}
	ownerForGrant, _ := rt.currentSessionUserID(r)
	if req.NoExpiry {
		if _, active, gerr := rt.activeGrantEnd(r.Context(), ownerForGrant); gerr != nil {
			rt.internalError(w, "api: create token: role grant lookup failed", gerr)
			return
		} else if active {
			writeError(w, http.StatusBadRequest, "a token cannot be created without an expiry while a temporary role grant is active")
			return
		}
		callerAbs, aerr := rt.callerAbilities(r)
		if aerr != nil || !hasAbility(callerAbs, AbilityRoot) {
			writeError(w, http.StatusForbidden, "only a root caller can create a token that never expires")
			return
		}
	} else if ttl > 0 {
		req.ExpiresInDays = int((ttl + hygieneDay - 1) / hygieneDay)
	} else if req.ExpiresInDays == 0 {
		req.ExpiresInDays = rt.defaultTokenLifetimeDays(r.Context())
	}
	lifetimeMsg, err := rt.tokenLifetimeProblem(r.Context(), req.ExpiresInDays)
	if err != nil {
		rt.internalError(w, "api: create token: load security policy failed", err)
		return
	}
	if lifetimeMsg != "" {
		writeError(w, http.StatusBadRequest, lifetimeMsg)
		return
	}

	callerAbilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: create token: resolve caller abilities failed", err)
		return
	}
	// A defaulted token never exceeds the caller: a read_write policy gives a reader a read token, not a 403.
	if defaulted && !req.AllowChanges && !hasAbility(callerAbilities, AbilityWrite) {
		req.Abilities = []string{AbilityRead}
	}
	for _, a := range req.Abilities {
		if a == AbilitySignInApprove {
			if !rt.signedInUserSession(r) {
				writeError(w, http.StatusForbidden, AbilitySignInApprove+" can only be granted from a signed-in dashboard or password session")
				return
			}
			continue
		}
		if a == AbilitySecretsReveal {
			if !rt.signedInUserSession(r) || !hasAbility(callerAbilities, AbilityReadSensitive) {
				writeError(w, http.StatusForbidden, AbilitySecretsReveal+" can only be granted from a signed-in session that holds "+AbilityReadSensitive)
				return
			}
			continue
		}
		if !hasAbility(callerAbilities, a) {
			writeError(w, http.StatusForbidden, fmt.Sprintf("cannot mint a token with abilities you don't hold yourself: %s", a))
			return
		}
	}

	var expiresAt *time.Time
	if ttl > 0 {
		expires := time.Now().Add(ttl)
		expiresAt = &expires
	} else if req.ExpiresInDays > 0 {
		expires := time.Now().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &expires
	}

	if expiresAt, err = rt.capExpiryAtGrant(r.Context(), ownerForGrant, expiresAt); err != nil {
		rt.internalError(w, "api: create token: role grant lookup failed", err)
		return
	}

	agent, err := validateAgentIdentity(req.Agent)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	scope, ok := rt.resolveTokenScope(w, r, req)
	if !ok {
		return
	}
	ownerID, _ := rt.currentSessionUserID(r)
	rt.libraryCreateToken(w, r, req, agent, ownerID, expiresAt, scope)
}

// sessionOrRootToken serves read-only token metadata to a session or to a
// bearer token holding root; creating and revoking stay session-only.
func (rt *Router) sessionOrRootToken(next http.HandlerFunc) http.HandlerFunc {
	session := rt.requireAuth(next)
	root := rt.requireAbility(AbilityRoot, next)
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := bearerToken(r); ok {
			root(w, r)
			return
		}
		session(w, r)
	}
}

// handleListTokens handles GET /api/v1/auth/tokens. Never returns a
// token secret, including for already-revoked rows: once a token is
// minted, its plaintext is gone from this API's world entirely.
func (rt *Router) handleListTokens(w http.ResponseWriter, r *http.Request) {
	callerID, _ := rt.currentSessionUserID(r)
	out, err := rt.libraryListTokens(r.Context(), callerID, rt.callerIsAdmin(r))
	if err != nil {
		rt.internalError(w, "api: list tokens failed", err)
		return
	}
	if pending, perr := rt.tokenStateLoad(r.Context(), tokenStateRotation); perr == nil {
		for i := range out {
			if at, ok := pending[out[i].ID]; ok {
				t := time.Unix(at, 0).UTC()
				out[i].RevokesAt = &t
			}
		}
	}
	query, ok := parseTokenListQuery(r.URL.Query(), ctxListMaxLimit(r.Context()))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid token list parameters")
		return
	}
	if !query.Paged {
		writeJSON(w, http.StatusOK, out)
		return
	}
	rt.writeTokenListPage(r.Context(), w, out, query)
}

// writeTokenListPage answers the filtered, sorted and paged list; counts cover the filtered set before paging.
func (rt *Router) writeTokenListPage(ctx context.Context, w http.ResponseWriter, all []tokenResource, q tokenListQuery) {
	now := time.Now()
	window := rt.tokenExpiryWindow(ctx)
	matched := make([]tokenResource, 0, len(all))
	for _, t := range all {
		if q.Filter.matches(t, now, window) {
			matched = append(matched, t)
		}
	}
	counts := countTokenStatuses(matched, now, window)
	if q.Groups {
		writeJSON(w, http.StatusOK, tokenGroupsPage{Groups: groupTokensByName(matched, now, window), Total: len(matched), CountsByStatus: counts})
		return
	}
	sortTokenResources(matched, q.Sort, q.Desc)
	page := tokenListPage{Items: []tokenResource{}, Total: len(matched), CountsByStatus: counts}
	if q.Offset < len(matched) {
		end := min(q.Offset+q.Limit, len(matched))
		page.Items = matched[q.Offset:end]
		if end < len(matched) {
			page.NextCursor = strconv.Itoa(end)
		}
	}
	writeJSON(w, http.StatusOK, page)
}

// tokenExpiryWindow is how far ahead a token counts as expiring.
func (rt *Router) tokenExpiryWindow(ctx context.Context) time.Duration {
	days := rt.tokenSettingInt(ctx, runtimesettings.KeyTokensExpiryWarningDays)
	return time.Duration(max(days, 1)) * hygieneDay
}

// handleRevokeToken handles DELETE /api/v1/auth/tokens/{id}. Idempotent
// at the store layer (RevokeAPIToken), so this only 404s for a token id
// that never existed at all, not one already revoked.
func (rt *Router) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	callerID, _ := rt.currentSessionUserID(r)
	if raw, ok := bearerToken(r); ok {
		// Revoking can only reduce access, so any valid token may end itself (id "self" or its own id) during an incident; never another token.
		self, serr := rt.lookupBearerToken(r.Context(), raw)
		if serr != nil || !rt.bearerStillUsable(r.Context(), self) {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		if id != "self" && id != self.ID {
			writeError(w, http.StatusForbidden, "a token can only revoke itself; use a signed-in session to revoke others")
			return
		}
		rt.revokeBearerSelf(w, r, self.ID)
		return
	}
	if !rt.callerIsAdmin(r) {
		owned, oerr := rt.tokens.GetAPITokenByID(r.Context(), id)
		if oerr == nil && owned.OwnerUserID != callerID {
			oerr = store.ErrAPITokenNotFound
		}
		if errors.Is(oerr, store.ErrAPITokenNotFound) {
			writeError(w, http.StatusNotFound, "token not found")
			return
		}
		if oerr != nil {
			rt.internalError(w, "api: revoke token: load failed", oerr, slog.String("token_id", id))
			return
		}
	}
	err := rt.libraryRevokeToken(r.Context(), id)
	if errors.Is(err, store.ErrAPITokenNotFound) {
		writeError(w, http.StatusNotFound, "token not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: revoke token failed", err, slog.String("token_id", id))
		return
	}
	rt.recordAudit(r.Context(), r, AbilityWrite, auditActorSession, callerID, "", http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// revokeBearerSelf finishes a self-revoke; requireAbility already audited the request with the token as actor.
func (rt *Router) revokeBearerSelf(w http.ResponseWriter, r *http.Request, id string) {
	err := rt.libraryRevokeToken(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
		rt.internalError(w, "api: revoke token failed", err, slog.String("token_id", id))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// signInApproveTokenProblem explains why a signin:approve token request is
// refused: never for an agent, and always with a bounded expiry.
func signInApproveTokenProblem(req createTokenRequest) string {
	if !slices.Contains(req.Abilities, AbilitySignInApprove) {
		return ""
	}
	if req.Agent != nil {
		return AbilitySignInApprove + " cannot be granted to an agent token"
	}
	maxDays := envInt(envSignInApproveTokenMaxDays, defaultSignInApproveTokenMaxDays)
	if req.ExpiresInDays == 0 || req.ExpiresInDays > maxDays {
		return fmt.Sprintf("a token with %s must expire within %d days: set expires_in_days from 1 to %d", AbilitySignInApprove, maxDays, maxDays)
	}
	return ""
}

// signedInUserSession reports a real user session: no bearer token and no
// pinned session link, each of which could otherwise escalate itself.
func (rt *Router) signedInUserSession(r *http.Request) bool {
	if _, ok := bearerToken(r); ok {
		return false
	}
	if _, pinned := rt.currentPinnedSession(r); pinned {
		return false
	}
	_, ok := rt.currentSessionUserID(r)
	return ok
}

// callerIsAdmin reports whether the session caller holds root.
func (rt *Router) callerIsAdmin(r *http.Request) bool {
	abilities, err := rt.callerAbilities(r)
	return err == nil && hasAbility(abilities, AbilityRoot)
}

// MintAPIToken generates, hashes, and persists a new API token,
// returning its plaintext exactly once, same as handleCreateToken's own
// response. Exported so a non-HTTP caller (cmd/levelrail's own internal
// AI assistant self-call token, minted once at startup rather than by a
// human through this handler) can mint through the identical path
// instead of duplicating it.
func MintAPIToken(ctx context.Context, tokens TokenStore, name string, abilities []string, expiresAt *time.Time) (string, store.APIToken, error) {
	return MintAgentAPIToken(ctx, tokens, name, abilities, expiresAt, agentIdentity{}, "")
}

// MintAgentAPIToken is MintAPIToken with an agent label and an owning user (empty for system tokens).
func MintAgentAPIToken(ctx context.Context, tokens TokenStore, name string, abilities []string, expiresAt *time.Time, agent agentIdentity, ownerUserID string) (string, store.APIToken, error) {
	plaintext, err := randomToken()
	if err != nil {
		return "", store.APIToken{}, fmt.Errorf("api: mint token: generate token: %w", err)
	}
	id, err := randomTokenID()
	if err != nil {
		return "", store.APIToken{}, fmt.Errorf("api: mint token: generate id: %w", err)
	}
	rec := store.APIToken{
		ID:        id,
		Name:      name,
		TokenHash: hashToken(plaintext),
		Abilities: abilities,
		CreatedAt: time.Now(),
		ExpiresAt: expiresAt,

		AgentName: agent.Name, AgentDescription: agent.Description,
		OwnerUserID: ownerUserID,
	}
	if err := tokens.SaveAPIToken(ctx, rec); err != nil {
		return "", store.APIToken{}, fmt.Errorf("api: mint token: save: %w", err)
	}
	return plaintext, rec, nil
}

// randomTokenID generates a short, URL-safe, non-secret identifier for
// a token row: distinct from the token's own secret value (hashToken
// covers that), this is just a stable handle a client uses to name the
// token in list/revoke calls, safe to log and display.
func randomTokenID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate token id: %w", err)
	}
	return "tok_" + base64.RawURLEncoding.EncodeToString(buf), nil
}
