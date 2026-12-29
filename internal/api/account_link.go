package api

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

// linkIdentity writes both identity tables or neither when the auth library is present.
func (rt *Router) linkIdentity(ctx context.Context, link store.OAuthIdentity) error {
	if rt.authEngine != nil {
		return rt.authEngine.LinkAccount(ctx, link)
	}
	return rt.oauthIdentities.SaveOAuthIdentity(ctx, link)
}

func (rt *Router) unlinkIdentity(ctx context.Context, userID, provider string) error {
	if rt.authEngine != nil {
		return rt.authEngine.UnlinkAccount(ctx, userID, provider)
	}
	return rt.accountDB().DeleteOAuthIdentityForUser(ctx, userID, provider)
}

func (rt *Router) unlinkSAML(ctx context.Context, userID, connID string) error {
	if rt.sso == nil || rt.authEngine == nil {
		return store.ErrOAuthIdentityNotFound
	}
	c, err := rt.sso.GetSSOConnection(ctx, connID)
	if errors.Is(err, store.ErrSSOConnectionNotFound) {
		return store.ErrOAuthIdentityNotFound
	}
	if err != nil {
		return err
	}
	return rt.authEngine.UnlinkSAMLIdentity(ctx, userID, c.LibraryID)
}

// appendSAMLAccounts adds the caller's SAML links, and the connections they can still link.
func (rt *Router) appendSAMLAccounts(ctx context.Context, userID string, out *linkedAccountsResponse) error {
	if rt.sso == nil || rt.authEngine == nil {
		return nil
	}
	held, err := rt.authEngine.SAMLLinkTimes(ctx, userID)
	if err != nil {
		return err
	}
	conns, err := rt.sso.ListSSOConnections(ctx)
	if err != nil {
		return err
	}
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	live := experimental.Enabled(experimental.SAMLSCIM) && rt.authEngine.SAMLEnabled()
	for _, c := range conns {
		if c.LibraryID == "" {
			continue
		}
		id := samlLinkPrefix + c.ID
		at, linked := held[c.LibraryID]
		if !linked {
			if live && samlUsable(c) && !slices.Contains(user.Abilities, AbilityRoot) {
				out.Available = append(out.Available, linkableProvider{Provider: id, Kind: linkKindSAML, DisplayName: c.Name})
			}
			continue
		}
		left, err := rt.usableSignInMethods(ctx, userID, signInRemoval{provider: id})
		if err != nil {
			return err
		}
		a := linkedAccount{Provider: id, Kind: linkKindSAML, DisplayName: c.Name, LinkedAt: at, ProviderEnabled: live && samlUsable(c), CanUnlink: left > 0}
		if !a.CanUnlink {
			a.BlockedReason = rt.unlinkBlockedReason(ctx, userID)
		}
		out.Linked = append(out.Linked, a)
	}
	return nil
}

// signInRemoval names the one method about to be taken away.
type signInRemoval struct {
	provider  string
	passkeyID string
}

// accountPasskeys lists a user's passkeys; an account the library never saw has none.
func (rt *Router) accountPasskeys(ctx context.Context, userID string) ([]authengine.Passkey, error) {
	if rt.mfaLib == nil || rt.mfaLib.mfa == nil || !rt.mfaLib.mfa.PasskeysAvailable() {
		return nil, nil
	}
	rows, err := rt.mfaLib.mfa.PasskeyList(ctx, userID)
	if errors.Is(err, authengine.ErrNotMapped) {
		return nil, nil
	}
	return rows, err
}

// providerUsable reports whether a sign-in through provider works right now.
func (rt *Router) providerUsable(ctx context.Context, provider string) (bool, error) {
	if rt.oauthSettings == nil || !rt.authLibOAuthActive() {
		return false, nil
	}
	s, err := rt.oauthSettings.GetOAuthProviderSettings(ctx, provider)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return s.Enabled, err
}

// usableSignInMethods counts the ways the account could really sign in once
// without is gone. An authenticator app alone is not one. An error means
// unknown, so callers refuse the removal.
func (rt *Router) usableSignInMethods(ctx context.Context, userID string, without signInRemoval) (int, error) {
	n := 0
	if !rt.ssoBlocksLocalSignIn(ctx, userID) {
		user, err := rt.auth.GetUserByID(ctx, userID)
		if err != nil {
			return 0, err
		}
		if user.PasswordHash != nil && *user.PasswordHash != "" {
			n++
		}
		keys, err := rt.accountPasskeys(ctx, userID)
		if err != nil {
			return 0, err
		}
		for _, k := range keys {
			if k.ID != without.passkeyID {
				n++
			}
		}
	}
	if rt.oauthIdentities != nil {
		ids, err := rt.oauthIdentities.ListOAuthIdentitiesForUser(ctx, userID)
		if err != nil {
			return 0, err
		}
		for _, i := range ids {
			if i.Provider == without.provider {
				continue
			}
			on, err := rt.providerUsable(ctx, i.Provider)
			if err != nil {
				return 0, err
			}
			if on {
				n++
			}
		}
	}
	saml, err := rt.samlWaysIn(ctx, userID, without.provider)
	if err != nil {
		return 0, err
	}
	return n + saml, nil
}

func (rt *Router) usableSAMLIdentities(ctx context.Context, userID string) (int, error) {
	return rt.samlWaysIn(ctx, userID, "")
}

// samlWaysIn counts usable SAML identities, leaving out the one named by without.
// Any accept rule must also pass for a connection to count.
func (rt *Router) samlWaysIn(ctx context.Context, userID, without string, accept ...func(store.SSOConnection) bool) (int, error) {
	if !experimental.Enabled(experimental.SAMLSCIM) || rt.sso == nil || rt.authEngine == nil || !rt.authEngine.SAMLEnabled() {
		return 0, nil
	}
	held, err := rt.authEngine.SAMLConnectionIDs(ctx, userID)
	if err != nil || len(held) == 0 {
		return 0, err
	}
	conns, err := rt.sso.ListSSOConnections(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range conns {
		rejected := slices.ContainsFunc(accept, func(ok func(store.SSOConnection) bool) bool { return !ok(c) })
		if samlUsable(c) && held[c.LibraryID] && samlLinkPrefix+c.ID != without && !rejected {
			n++
		}
	}
	return n, nil
}

// handleUnlinkProvider handles DELETE /api/v1/auth/link/{provider}: the caller
// drops one linked sign-in provider after a fresh proof, never its last way in.
func (rt *Router) handleUnlinkProvider(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	provider := r.PathValue("provider")
	connID, isSAML := strings.CutPrefix(provider, samlLinkPrefix)
	if !isSAML && !isValidOAuthProvider(provider) {
		writeError(w, http.StatusNotFound, "unknown oauth provider")
		return
	}
	if rt.accountDB() == nil || rt.oauthIdentities == nil {
		writeError(w, http.StatusNotImplemented, "linked providers are not available on this server")
		return
	}
	var proof stepUpProof
	if err := decodeJSONBody(r, &proof); err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	if !rt.requireLinkProof(w, r, userID, viaSession, &proof, "unlink a sign-in provider") {
		return
	}
	accountMutationMu.Lock()
	defer accountMutationMu.Unlock()
	left, err := rt.usableSignInMethods(r.Context(), userID, signInRemoval{provider: provider})
	if err != nil {
		rt.internalError(w, "api: unlink provider: count sign-in methods failed", err)
		return
	}
	if left == 0 {
		if rt.unlinkBlockedReason(r.Context(), userID) == linkBlockedSSORequired {
			writeCodedError(w, http.StatusConflict, linkBlockedSSORequired, "single sign-on is required here, so your password and passkeys cannot be used: link another provider first")
			return
		}
		writeCodedError(w, http.StatusConflict, codeLastSignInMethod, "this is your only way to sign in: set a password or add a passkey first")
		return
	}
	unlink := func() error { return rt.unlinkIdentity(r.Context(), userID, provider) }
	if isSAML {
		unlink = func() error { return rt.unlinkSAML(r.Context(), userID, connID) }
	}
	if err := unlink(); err != nil {
		if errors.Is(err, store.ErrOAuthIdentityNotFound) {
			writeError(w, http.StatusNotFound, "this provider is not linked")
			return
		}
		rt.internalError(w, "api: unlink provider failed", err, slog.String("provider", provider))
		return
	}
	rt.recordAccountActionDetail(r, userID, viaSession, accountEventProviderUnlinked, http.StatusNoContent, provider)
	rt.mailAccountChange(r.Context(), userID, accountEventProviderUnlinked)
	w.WriteHeader(http.StatusNoContent)
}

const (
	linkProofStepUp       = "step_up"
	linkProofRecentSignIn = "recent_sign_in"
	linkBlockedLastMethod = codeLastSignInMethod
	linkKindSAML          = "saml"
	// Enforcement, not a missing password, is what leaves no other way in.
	linkBlockedSSORequired = "sso_required_method"
)

func (rt *Router) unlinkBlockedReason(ctx context.Context, userID string) string {
	if rt.ssoBlocksLocalSignIn(ctx, userID) {
		return linkBlockedSSORequired
	}
	return linkBlockedLastMethod
}

type linkedAccount struct {
	Provider        string    `json:"provider"`
	Kind            string    `json:"kind,omitempty"`
	DisplayName     string    `json:"display_name,omitempty"`
	AccountLabel    string    `json:"account_label,omitempty"`
	LinkedAt        time.Time `json:"linked_at"`
	ProviderEnabled bool      `json:"provider_enabled"`
	CanUnlink       bool      `json:"can_unlink"`
	BlockedReason   string    `json:"blocked_reason,omitempty"`
}

type linkableProvider struct {
	Provider    string `json:"provider"`
	Kind        string `json:"kind,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

type linkedAccountsResponse struct {
	Linked    []linkedAccount    `json:"linked"`
	Available []linkableProvider `json:"available"`
	Proof     string             `json:"proof"`
}

// handleListLinkedAccounts lists the caller's linked sign-in providers and those
// still available, never the external account id.
func (rt *Router) handleListLinkedAccounts(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityReadSensitive)
	if !ok {
		return
	}
	if rt.oauthIdentities == nil || rt.oauthSettings == nil {
		writeError(w, http.StatusNotImplemented, "linked providers are not available on this server")
		return
	}
	ctx := r.Context()
	ids, err := rt.oauthIdentities.ListOAuthIdentitiesForUser(ctx, userID)
	if err != nil {
		rt.internalError(w, "api: list linked accounts failed", err)
		return
	}
	settings, err := rt.oauthSettings.ListOAuthProviderSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: list linked accounts: load providers failed", err)
		return
	}
	stepUp, err := rt.accountCanStepUp(ctx, userID)
	if err != nil {
		rt.internalError(w, "api: list linked accounts: read proofs failed", err)
		return
	}
	out := linkedAccountsResponse{Linked: []linkedAccount{}, Available: []linkableProvider{}, Proof: linkProofRecentSignIn}
	if stepUp {
		out.Proof = linkProofStepUp
	}
	byName := make(map[string]store.OAuthProviderSettings, len(settings))
	for _, s := range settings {
		byName[s.Provider] = s
	}
	linked := make(map[string]bool, len(ids))
	for _, i := range ids {
		linked[i.Provider] = true
		left, err := rt.usableSignInMethods(ctx, userID, signInRemoval{provider: i.Provider})
		if err != nil {
			rt.internalError(w, "api: list linked accounts: count sign-in methods failed", err)
			return
		}
		a := linkedAccount{
			Provider: i.Provider, DisplayName: byName[i.Provider].DisplayName, AccountLabel: i.AccountLabel,
			LinkedAt: i.CreatedAt, ProviderEnabled: byName[i.Provider].Enabled, CanUnlink: left > 0,
		}
		if !a.CanUnlink {
			a.BlockedReason = rt.unlinkBlockedReason(ctx, userID)
		}
		out.Linked = append(out.Linked, a)
	}
	for _, s := range settings {
		if s.Enabled && !linked[s.Provider] && canLinkOAuthProvider(s.Provider) {
			out.Available = append(out.Available, linkableProvider{Provider: s.Provider, DisplayName: s.DisplayName})
		}
	}
	if err := rt.appendSAMLAccounts(ctx, userID, &out); err != nil {
		rt.internalError(w, "api: list linked accounts: load saml failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
