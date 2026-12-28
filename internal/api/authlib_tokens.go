package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

// authLibState holds the library engine that serves tokens and device login.
type authLibState struct {
	tokens *authengine.Engine
	device *authengine.Engine
}

// lookupBearerToken resolves a raw bearer secret to a token record, capped by
// the linked agent when there is one.
func (rt *Router) lookupBearerToken(ctx context.Context, raw string) (*store.APIToken, error) {
	rec, err := rt.lookupBearerRecord(ctx, raw)
	if err != nil {
		return nil, err
	}
	if err := rt.bindAgent(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// lookupBearerRecord reads through the library, falling back to the platform table for system-minted tokens.
func (rt *Router) lookupBearerRecord(ctx context.Context, raw string) (*store.APIToken, error) {
	rec, err := rt.authLib.tokens.LookupBearer(ctx, raw)
	switch {
	case errors.Is(err, authengine.ErrTokenUnknown):
		return rt.legacySystemToken(ctx, raw)
	case errors.Is(err, authengine.ErrTokenRejected):
		return nil, store.ErrAPITokenNotFound
	case err != nil:
		return nil, fmt.Errorf("api: library token lookup: %w", err)
	}
	out := libraryTokenToStore(rec)
	out.Abilities = rt.clampToOwnerAbilities(ctx, out.OwnerUserID, out.Abilities)
	if !rt.mcpOAuthAudienceOK(ctx, out) {
		return nil, store.ErrAPITokenNotFound
	}
	return out, nil
}

// legacySystemToken serves tokens the library never holds (system-minted, no
// owner). An owned token from before the library is imported on first use.
func (rt *Router) legacySystemToken(ctx context.Context, raw string) (*store.APIToken, error) {
	digest := hashToken(raw)
	rec, err := rt.tokens.GetAPITokenByHash(ctx, digest)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(rec.TokenHash), []byte(digest)) != 1 {
		return nil, store.ErrAPITokenNotFound
	}
	if rec.OwnerUserID == "" {
		return rec, nil
	}
	return rt.importLegacyOwnedToken(ctx, raw, rec)
}

// importLegacyOwnedToken moves an owned pre-library token into the library,
// then serves it from there so abilities come from one place. Anything other
// than a clean import refuses the token.
func (rt *Router) importLegacyOwnedToken(ctx context.Context, raw string, rec *store.APIToken) (*store.APIToken, error) {
	if !rt.mcpOAuthAudienceOK(ctx, rec) {
		return nil, store.ErrAPITokenNotFound
	}
	res, err := rt.authLib.tokens.ImportLegacyToken(ctx, *rec)
	switch {
	case errors.Is(err, authengine.ErrLegacyAlreadyLinked):
		rt.logger.Warn("api: owned token missing from the auth library", slog.String("token_id", rec.ID))
		return nil, store.ErrAPITokenNotFound
	case err != nil:
		if _, again := rt.authLib.tokens.LookupBearer(ctx, raw); again != nil {
			rt.logger.Error("api: legacy token import failed", slog.String("token_id", rec.ID), slog.String("error", err.Error()))
			return nil, store.ErrAPITokenNotFound
		}
	case !res.Migrated:
		rt.logger.Info("api: legacy token not migrated", slog.String("token_id", rec.ID), slog.String("reason", res.SkipReason))
		return nil, store.ErrAPITokenNotFound
	default:
		rt.logger.Info("api: legacy token migrated", slog.String("token_id", rec.ID))
	}
	lib, err := rt.authLib.tokens.LookupBearer(ctx, raw)
	switch {
	case errors.Is(err, authengine.ErrTokenUnknown), errors.Is(err, authengine.ErrTokenRejected):
		return nil, store.ErrAPITokenNotFound
	case err != nil:
		return nil, fmt.Errorf("api: library token lookup after import: %w", err)
	}
	out := libraryTokenToStore(lib)
	out.Abilities = rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, out.Abilities)
	return out, nil
}

func libraryTokenToStore(r authengine.TokenRecord) *store.APIToken {
	return &store.APIToken{
		ID: r.ID, Name: r.Name, TokenHash: r.HashHex, Abilities: r.Abilities, CreatedAt: r.CreatedAt,
		LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt, RevokedAt: r.RevokedAt,
		AgentName: r.AgentName, OwnerUserID: r.OwnerLegacyID,
	}
}

// libraryCreateToken is handleCreateToken's mint step when tokens run on the
// library. The platform table gets a matching row for the agent description and system listing.
func (rt *Router) libraryCreateToken(w http.ResponseWriter, r *http.Request, req createTokenRequest, agent agentIdentity, ownerID string, expiresAt *time.Time, scope *store.APITokenScope) {
	legacyID, err := randomTokenID()
	if err != nil {
		rt.internalError(w, "api: create token: generate id failed", err)
		return
	}
	raw, rec, err := rt.authLib.tokens.MintToken(r.Context(), authengine.MintInput{
		OwnerLegacyID: ownerID, Name: req.Name, Abilities: req.Abilities,
		ExpiresAt: expiresAt, AgentName: agent.Name,
	})
	if err != nil {
		rt.internalError(w, "api: create token: library mint failed", err)
		return
	}
	legacy := store.APIToken{
		ID: legacyID, Name: rec.Name, TokenHash: rec.HashHex, Abilities: req.Abilities, CreatedAt: rec.CreatedAt,
		ExpiresAt: expiresAt, AgentName: agent.Name, AgentDescription: agent.Description, OwnerUserID: ownerID,
	}
	if err := rt.tokens.SaveAPIToken(r.Context(), legacy); err != nil {
		if rerr := rt.authLib.tokens.RevokeToken(r.Context(), rec.EngineID); rerr != nil {
			rt.logger.Error("api: create token: revoke after failed mirror", slog.String("token_id", legacyID), slog.String("error", rerr.Error()))
		}
		rt.internalError(w, "api: create token: mirror save failed", err, slog.String("token_id", legacyID))
		return
	}
	if !rt.saveTokenScope(w, r, legacyID, rec.EngineID, scope) {
		return
	}
	if !rt.saveTokenNetworks(w, r, legacyID, rec.EngineID, req.AllowedNetworks) {
		return
	}
	if err := rt.authLib.tokens.LinkToken(r.Context(), legacyID, rec.EngineID); err != nil {
		rt.internalError(w, "api: create token: link failed", err, slog.String("token_id", legacyID))
		return
	}
	rt.recordAudit(r.Context(), r, AbilityWrite, auditActorSession, ownerID, "", http.StatusCreated)
	res := rt.withPolicyAccess(r.Context(), toTokenResource(legacy))
	res.Scope = rt.tokenScopeOf(r.Context(), legacyID)
	res.AllowedNetworks = req.AllowedNetworks
	writeJSON(w, http.StatusCreated, createTokenResponse{tokenResource: res, Token: raw})
}

// libraryListTokens is handleListTokens when tokens run on the library.
func (rt *Router) libraryListTokens(ctx context.Context, callerID string, admin bool) ([]tokenResource, error) {
	owner := callerID
	if admin {
		owner = ""
	}
	recs, err := rt.authLib.tokens.ListTokens(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("api: list tokens: %w", err)
	}
	legacy, err := rt.tokens.ListAPITokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list tokens: legacy mirror: %w", err)
	}
	byID := make(map[string]store.APIToken, len(legacy))
	for _, l := range legacy {
		byID[l.ID] = l
	}
	merged := make([]store.APIToken, 0, len(recs))
	for _, r := range recs {
		t := *libraryTokenToStore(r)
		t.AgentDescription = byID[r.ID].AgentDescription
		merged = append(merged, t)
		delete(byID, r.ID)
	}
	if admin {
		for _, l := range byID {
			if l.OwnerUserID == "" {
				merged = append(merged, l)
			}
		}
	}
	if len(merged) == 0 {
		return []tokenResource{}, nil
	}
	slices.SortStableFunc(merged, func(a, b store.APIToken) int { return b.CreatedAt.Compare(a.CreatedAt) })
	bindings, err := rt.instance.ListTokenBindings(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list tokens: bindings: %w", err)
	}
	networks, err := rt.listTokenNetworks(ctx)
	if err != nil {
		return nil, err
	}
	confirm, err := rt.listTokenConfirm(ctx)
	if err != nil {
		return nil, err
	}
	policyAccess := rt.tokenPolicyAccess(ctx)
	scopeOf := rt.tokenScopeLookup(ctx)
	out := make([]tokenResource, 0, len(merged))
	now := time.Now()
	for _, t := range merged {
		if spentAITurnToken(t, now) {
			continue
		}
		res := policyAccess(toTokenResource(t))
		res.Scope = scopeOf(t.ID)
		res.InstanceID, res.LastIP = bindings[t.ID].InstanceID, bindings[t.ID].LastIP
		client := bindings[t.ID].Client
		res.ClientOS, res.ClientArch, res.ClientVersion = client.OS, client.Arch, client.Version
		res.AllowedNetworks = networks[t.ID]
		res.ConfirmDestructive = confirm[t.ID]
		out = append(out, res)
	}
	return out, nil
}

// libraryRevokeToken revokes in the library and in the legacy mirror, and ends
// the OAuth grant the token belongs to so a purged token row cannot let a
// refresh resume access. It returns store.ErrAPITokenNotFound for an unknown id.
func (rt *Router) libraryRevokeToken(ctx context.Context, id string) error {
	err := rt.revokeTokenRows(ctx, id)
	if st := rt.mcpOAuth(); st != nil {
		if g, gerr := st.GetMCPOAuthGrantByToken(ctx, id); gerr == nil && !g.Revoked {
			if _, rerr := st.RevokeMCPOAuthGrant(ctx, g.ID, nowUnix()); rerr != nil {
				rt.logger.Error("api: revoke oauth grant of token failed", "grant_id", g.ID)
			}
		}
	}
	return err
}

func (rt *Router) revokeTokenRows(ctx context.Context, id string) error {
	err := rt.authLib.tokens.RevokeToken(ctx, id)
	if errors.Is(err, authengine.ErrTokenUnknown) {
		return rt.tokens.RevokeAPIToken(ctx, id)
	}
	if err != nil {
		return fmt.Errorf("api: revoke token: %w", err)
	}
	if lerr := rt.tokens.RevokeAPIToken(ctx, id); lerr != nil && !errors.Is(lerr, store.ErrAPITokenNotFound) {
		return fmt.Errorf("api: revoke token: legacy mirror: %w", lerr)
	}
	return nil
}
