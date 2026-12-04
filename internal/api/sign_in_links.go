package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// signInLinkIDPrefix marks links a CLI made for its own account; their redemption is same-origin only.
const signInLinkIDPrefix = "sil_"

const signInLinkAuditPrefix = "sign-in-link:"

type signInLinkResponse struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
	Abilities []string  `json:"abilities"`
}

func (rt *Router) signInLinkLimiter() *apiRateLimiter {
	rt.codeLogin.linkOnce.Do(func() {
		l := newWindowRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeyAuthSignInLinkPerHour, 0), time.Hour)
		if rt.runtimeSettings != nil {
			rt.limitSource(l, runtimesettings.KeyAuthSignInLinkPerHour)
		}
		rt.codeLogin.links = l
	})
	return rt.codeLogin.links
}

// handleMintSignInLink handles POST /api/v1/auth/sign-in-links: a user's own API
// token trades for a one-time link whose browser session is pinned to that token,
// so it can never do more than the token and its owner can right now.
func (rt *Router) handleMintSignInLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw, ok := bearerToken(r)
	if _, err := r.Cookie(sessionCookieName); err == nil || !ok {
		writeError(w, http.StatusForbidden, "a sign-in link is made with an API token, not a browser session")
		return
	}
	rec, err := rt.lookupBearerToken(ctx, raw)
	if err != nil {
		rt.internalError(w, "api: sign-in link: load token failed", err)
		return
	}
	if rec.AgentName != "" || rec.AgentID != "" || rec.Name == AIAssistantTokenName {
		writeError(w, http.StatusForbidden, "agent tokens cannot make sign-in links")
		return
	}
	if rec.OwnerUserID == "" {
		writeError(w, http.StatusForbidden, "this token belongs to no account; sign in with an account token")
		return
	}
	if _, usable, _ := rt.pinnedOrigin(ctx, rec.ID); !usable {
		writeCodedError(w, http.StatusForbidden, errCodeTokenIPNotAllowed, "this token cannot back a browser session (limited to networks, rotated or ended)")
		return
	}
	user, err := rt.auth.GetUserByID(ctx, rec.OwnerUserID)
	if err != nil {
		rt.internalError(w, "api: sign-in link: load owner failed", err)
		return
	}
	if allowed, retry := rt.signInLinkLimiter().allow(user.ID); !allowed {
		writeRateLimited(w, retry)
		return
	}
	plaintext, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: sign-in link: generate token failed", err)
		return
	}
	id, err := randomOpaqueID(signInLinkIDPrefix)
	if err != nil {
		rt.internalError(w, "api: sign-in link: generate id failed", err)
		return
	}
	ttl := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAuthSignInLinkTTLSeconds)) * time.Second
	now := time.Now().UTC()
	link := store.SessionLinkToken{
		ID: id, PrincipalType: store.PrincipalTypeToken, PrincipalID: rec.ID,
		Abilities: rec.Abilities, DisplayName: user.DisplayName, TokenHash: hashToken(plaintext),
		CreatedAt: now, ExpiresAt: now.Add(ttl),
	}
	if link.DisplayName == "" {
		link.DisplayName = user.Email
	}
	if err := rt.sessionLinkTokens.SaveSessionLinkToken(ctx, link); err != nil {
		rt.internalError(w, "api: sign-in link: save failed", err)
		return
	}
	rt.auditSignInLink(ctx, r, rec.ID, rec.Name, store.AuditActionSignInLinkMint, id, http.StatusCreated)
	// A fragment never reaches a server, proxy or access log.
	url := strings.Replace(rt.sessionLinkURL(r, plaintext), "?session_link=", "#session_link=", 1)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, signInLinkResponse{URL: url, ExpiresAt: link.ExpiresAt, ExpiresIn: int(ttl.Seconds()), Abilities: nonNilStrings(rec.Abilities)})
}

func (rt *Router) auditSignInLink(ctx context.Context, r *http.Request, tokenID, tokenName, action, linkID string, status int) {
	rt.auditSignIn(ctx, r, signInActor{kind: "token", id: tokenID, name: tokenName}, action, signInLinkAuditPrefix+linkID, status)
}

// codeDeliverable reports whether a sign-in code could reach anyone here. It is
// instance wide on purpose, so it says nothing about any one account.
func (rt *Router) codeDeliverable(ctx context.Context) bool {
	if rt.emailReady(ctx) {
		return true
	}
	if rt.libSessions == nil {
		return true
	}
	live, err := rt.libSessions.AnyLive(ctx)
	if err != nil {
		rt.logger.Warn("api: login options: live session check failed", slog.String("error", err.Error()))
		return true
	}
	return live
}
