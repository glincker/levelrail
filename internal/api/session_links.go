package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// sessionLinkTokenTTL bounds how long a minted session link can be
// redeemed: short, since possessing it is root-equivalent (see
// handleMintSessionLink's own doc comment). Deliberately not the
// resulting session's own lifetime, which still uses rt.sessions.ttl
// like any ordinary login.
const sessionLinkTokenTTL = 2 * time.Minute

const sessionLinkTokenIDPrefix = "sl_"

func randomSessionLinkTokenID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate session link token id: %w", err)
	}
	return sessionLinkTokenIDPrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

type mintSessionLinkResponse struct {
	Token string `json:"token"`
	URL   string `json:"url"`
}

// resolveMintingPrincipal resolves the caller a session link is minted
// on behalf of: the same session-or-token resolution callerPrincipal
// uses, but also returning a human-readable display name, which
// callerPrincipal's own callers never needed. Only ever called from
// behind requireAbility(AbilityRoot, ...), so a resolution failure here
// means a lookup race (e.g. the user/token was deleted between the
// ability check and this handler running), not an auth gap.
func (rt *Router) resolveMintingPrincipal(r *http.Request) (principalType, principalID, displayName string, abilities []string, err error) {
	if userID, ok := rt.currentSessionUserID(r); ok {
		user, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return "", "", "", nil, fmt.Errorf("api: load minting user %q: %w", userID, err)
		}
		return store.PrincipalTypeUser, userID, user.DisplayName, user.Abilities, nil
	}
	if token, ok := bearerToken(r); ok {
		rec, err := rt.lookupBearerToken(r.Context(), token)
		if err != nil {
			return "", "", "", nil, fmt.Errorf("api: load minting token: %w", err)
		}
		name := rec.Name
		if name == "" {
			name = rec.ID
		}
		return store.PrincipalTypeToken, rec.ID, name, rec.Abilities, nil
	}
	return "", "", "", nil, errors.New("api: no authenticated principal on request")
}

// handleMintSessionLink handles POST /api/v1/auth/session-links: mints a
// short-lived, single-use token that GET
// .../session-links/{token}/consume exchanges for a real session
// carrying the minting caller's own abilities, no password involved.
// Gated AbilityRoot (router.go's route registration): minting one is
// root-equivalent, since redeeming it establishes a session with
// whatever abilities the minting caller itself held.
func (rt *Router) handleMintSessionLink(w http.ResponseWriter, r *http.Request) {
	if s := rt.tokenNetworkDB(); s != nil && !rt.signedInUserSession(r) {
		if self := rt.selfTokenID(r); self != "" {
			if list, err := s.GetAPITokenNetworks(r.Context(), self); err != nil || len(list) > 0 {
				// The session a link makes would not carry the token's network limit.
				writeCodedError(w, http.StatusForbidden, errCodeTokenIPNotAllowed, "a token limited to networks cannot mint a session link")
				return
			}
		}
	}
	principalType, principalID, displayName, abilities, err := rt.resolveMintingPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: mint session link: resolve principal failed", err)
		return
	}

	if principalType == store.PrincipalTypeUser {
		rt.mintLibSessionLink(w, r, principalID)
		return
	}

	plaintext, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: mint session link: generate token failed", err)
		return
	}
	id, err := randomSessionLinkTokenID()
	if err != nil {
		rt.internalError(w, "api: mint session link: generate id failed", err)
		return
	}

	now := time.Now().UTC()
	rec := store.SessionLinkToken{
		ID:            id,
		PrincipalType: principalType,
		PrincipalID:   principalID,
		Abilities:     abilities,
		DisplayName:   displayName,
		TokenHash:     hashToken(plaintext),
		CreatedAt:     now,
		ExpiresAt:     now.Add(sessionLinkTokenTTL),
	}
	if err := rt.sessionLinkTokens.SaveSessionLinkToken(r.Context(), rec); err != nil {
		rt.internalError(w, "api: mint session link: save failed", err)
		return
	}

	writeJSON(w, http.StatusCreated, mintSessionLinkResponse{
		Token: plaintext,
		URL:   rt.sessionLinkURL(r, plaintext),
	})
}

// sessionLinkURL builds an absolute link. The primary domain is used only
// when the request itself came over HTTPS; otherwise the request's own
// scheme and host win, so plain-http instances never get an https link.
func (rt *Router) sessionLinkURL(r *http.Request, token string) string {
	const path = "/login?session_link="
	if rt.dashboardURL() == "" && requestIsHTTPS(r) {
		if base, err := rt.controlPlaneBaseURL(r.Context()); err == nil {
			return base + path + token
		}
	}
	return rt.mobileServerURL(r) + path + token
}

// errInvalidOrExpiredSessionLink covers every way a session-link token
// can fail (not found, expired, used): distinguishing them isn't worth
// the complexity, matching errInvalidOrExpiredResetToken's own reasoning.
var errInvalidOrExpiredSessionLink = errors.New("invalid or expired session link")

// handleConsumeSessionLinkGET answers the retired GET form, which put the
// bearer-equivalent token in the URL path.
func (rt *Router) handleConsumeSessionLinkGET(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", http.MethodPost)
	writeError(w, http.StatusMethodNotAllowed, "session links are redeemed with POST /api/v1/auth/session-links/consume and the token in the JSON body")
}

type sessionLinkBody struct {
	Token         string `json:"token"`
	Confirm       bool   `json:"confirm"`
	SwitchAccount bool   `json:"switch_account"`
}

func decodeSessionLinkBody(w http.ResponseWriter, r *http.Request) (sessionLinkBody, bool) {
	var body sessionLinkBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.Token == "" {
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredSessionLink.Error())
		return body, false
	}
	return body, true
}

// handleConsumeSessionLink handles POST
// /api/v1/auth/session-links/consume (token in the JSON body, never a URL
// path, so it stays out of access logs): unauthenticated by
// necessity, gated by possession of the token itself, the same shape
// handleResetPassword uses. A user-minted link establishes an ordinary
// session for that user; a token-minted link establishes a pinned
// session carrying the mint-time snapshot (see sessionStore.createPinned),
// since an API token has no user row to attach a normal session to.
func (rt *Router) handleConsumeSessionLink(w http.ResponseWriter, r *http.Request) {
	if !rt.allowTokenRedeem(w, r, "session-link-consume") {
		return
	}
	if crossOriginRequest(r) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
		return
	}
	body, ok := decodeSessionLinkBody(w, r)
	if !ok {
		return
	}
	token := body.Token
	target, ok, err := rt.sessionLinkTarget(r.Context(), token)
	if err != nil {
		rt.internalError(w, "api: consume session link: load link failed", err)
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredSessionLink.Error())
		return
	}
	replaced, ok := rt.allowSessionLinkUse(w, r, target, body)
	if !ok {
		return
	}
	rec := target.pinned
	if rec == nil {
		if rt.consumeLibSessionLink(w, r, token) && replaced != "" {
			rt.sessions.revoke(replaced)
		}
		return
	}

	// Claimed before a session is established, not after: the single
	// atomic point two concurrent requests holding the same token race
	// on, so at most one can proceed past it (see ClaimSessionLinkToken's
	// own doc comment).
	if err := rt.sessionLinkTokens.ClaimSessionLinkToken(r.Context(), rec.ID); errors.Is(err, store.ErrSessionLinkTokenAlreadyUsed) {
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredSessionLink.Error())
		return
	} else if err != nil {
		rt.internalError(w, "api: consume session link: claim failed", err)
		return
	}

	sessionToken, err := rt.sessions.createPinned(rec.PrincipalID, rec.Abilities, rec.DisplayName)
	if err != nil {
		rt.internalError(w, "api: consume session link: create pinned session failed", err)
		return
	}
	if replaced != "" {
		rt.sessions.revoke(replaced)
	}
	setSessionCookie(w, r, sessionToken, time.Now().Add(rt.sessions.lifetime()))
	if target.confirmRequired {
		rt.auditSignInLink(r.Context(), r, rec.PrincipalID, rec.DisplayName, store.AuditActionSignInLinkUse, rec.ID, http.StatusOK)
	}
	// Email has no real meaning for a token principal (there is no user
	// row), but the frontend's login response always reads this field as
	// "username" to display and locally record who's signed in, so it's
	// set to the same display name rather than left blank.
	writeJSON(w, http.StatusOK, loginResponse{Email: rec.DisplayName, DisplayName: rec.DisplayName})
}
