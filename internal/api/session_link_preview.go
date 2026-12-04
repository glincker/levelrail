package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	errCodeSessionLinkConfirm      = "session_link_confirm_required"
	errCodeSessionLinkOtherAccount = "session_link_other_account"
)

// linkAccount identifies who a link or a cookie signs in as; label comes from the server only.
type linkAccount struct {
	key    string
	label  string
	cookie string
}

type sessionLinkTarget struct {
	account linkAccount
	// pinned is nil for a link held by the auth library.
	pinned          *store.SessionLinkToken
	confirmRequired bool
}

type sessionLinkPreviewResponse struct {
	Email            string `json:"email"`
	ConfirmRequired  bool   `json:"confirm_required"`
	DifferentAccount bool   `json:"different_account"`
	CurrentEmail     string `json:"current_email,omitempty"`
}

// sessionLinkTarget reads a live link without consuming it.
func (rt *Router) sessionLinkTarget(ctx context.Context, token string) (sessionLinkTarget, bool, error) {
	// ref: 1985990325f8
	rec, err := rt.sessionLinkTokens.GetSessionLinkTokenByHash(ctx, hashToken(token))
	if errors.Is(err, store.ErrSessionLinkTokenNotFound) {
		userID, ok, perr := rt.libSessions.PeekLink(ctx, token)
		if perr != nil || !ok {
			return sessionLinkTarget{}, false, perr
		}
		account, aerr := rt.userAccount(ctx, userID)
		if errors.Is(aerr, store.ErrUserNotFound) {
			return sessionLinkTarget{}, false, nil
		}
		return sessionLinkTarget{account: account}, aerr == nil, aerr
	}
	if err != nil {
		return sessionLinkTarget{}, false, fmt.Errorf("api: load session link: %w", err)
	}
	if rec.UsedAt != nil || time.Now().After(rec.ExpiresAt) || rec.PrincipalType != store.PrincipalTypeToken {
		return sessionLinkTarget{}, false, nil
	}
	if _, usable, _ := rt.pinnedOrigin(ctx, rec.PrincipalID); !usable {
		return sessionLinkTarget{}, false, nil
	}
	account, err := rt.tokenAccount(ctx, rec.PrincipalID)
	if err != nil {
		return sessionLinkTarget{}, false, err
	}
	return sessionLinkTarget{account: account, pinned: rec, confirmRequired: strings.HasPrefix(rec.ID, signInLinkIDPrefix)}, true, nil
}

func (rt *Router) userAccount(ctx context.Context, userID string) (linkAccount, error) {
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return linkAccount{}, fmt.Errorf("api: load link account: %w", err)
	}
	return linkAccount{key: user.ID, label: user.Email}, nil
}

// tokenAccount is the token's owner, or the token itself when nobody owns it.
func (rt *Router) tokenAccount(ctx context.Context, tokenID string) (linkAccount, error) {
	rec, err := rt.tokens.GetAPITokenByID(ctx, tokenID)
	if err != nil {
		return linkAccount{}, fmt.Errorf("api: load link token: %w", err)
	}
	if rec.OwnerUserID != "" {
		return rt.userAccount(ctx, rec.OwnerUserID)
	}
	label := rec.Name
	if label == "" {
		label = rec.ID
	}
	return linkAccount{key: "token:" + rec.ID, label: label}, nil
}

// cookieAccount is who the request's cookie is signed in as; an unreadable session is an error.
func (rt *Router) cookieAccount(r *http.Request) (linkAccount, bool, error) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return linkAccount{}, false, nil
	}
	ctx := r.Context()
	var account linkAccount
	if pinned, found, usable := rt.pinnedSessionFor(r); found {
		if !usable {
			return linkAccount{}, false, nil
		}
		account, err = rt.tokenAccount(ctx, pinned.userID)
	} else {
		if perr := rt.sessions.pinnedFailure(ctx, c.Value); perr != nil {
			return linkAccount{}, false, fmt.Errorf("api: read pinned session: %w", perr)
		}
		sess, ok, rerr := rt.sessions.resolve(ctx, c.Value)
		if rerr != nil || !ok {
			return linkAccount{}, false, rerr
		}
		account, err = rt.userAccount(ctx, sess.userID)
	}
	if err != nil {
		return linkAccount{}, false, err
	}
	account.cookie = c.Value
	return account, true, nil
}

// allowSessionLinkUse refuses, before anything is consumed, a link that was not
// explicitly chosen. replaced is the cookie of the session a switch must end.
func (rt *Router) allowSessionLinkUse(w http.ResponseWriter, r *http.Request, target sessionLinkTarget, body sessionLinkBody) (replaced string, ok bool) {
	if target.confirmRequired {
		if refuseUnsafeSignInPOST(w, r) {
			return "", false
		}
		if !body.Confirm {
			writeCodedError(w, http.StatusConflict, errCodeSessionLinkConfirm, "confirm which account this link signs in to")
			return "", false
		}
	}
	current, signedIn, err := rt.cookieAccount(r)
	if err != nil {
		rt.sessionUnknown(w, err)
		return "", false
	}
	if !signedIn || current.key == target.account.key {
		return "", true
	}
	if !body.SwitchAccount {
		writeCodedError(w, http.StatusConflict, errCodeSessionLinkOtherAccount, "this browser is signed in to a different account")
		return "", false
	}
	return current.cookie, true
}

// handlePreviewSessionLink handles POST /api/v1/auth/session-links/preview: says
// which account a link signs in to, without consuming it.
func (rt *Router) handlePreviewSessionLink(w http.ResponseWriter, r *http.Request) {
	if !rt.allowTokenRedeem(w, r, "session-link-preview") || refuseUnsafeSignInPOST(w, r) {
		return
	}
	body, ok := decodeSessionLinkBody(w, r)
	if !ok {
		return
	}
	target, ok, err := rt.sessionLinkTarget(r.Context(), body.Token)
	if err != nil {
		rt.internalError(w, "api: preview session link: load link failed", err)
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredSessionLink.Error())
		return
	}
	current, signedIn, err := rt.cookieAccount(r)
	if err != nil {
		rt.sessionUnknown(w, err)
		return
	}
	out := sessionLinkPreviewResponse{Email: target.account.label, ConfirmRequired: target.confirmRequired}
	if signedIn {
		out.CurrentEmail = current.label
		out.DifferentAccount = current.key != target.account.key
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// pinnedInstanceOK holds a link session to the same instance binding its token has as a bearer.
func (rt *Router) pinnedInstanceOK(r *http.Request, tokenID string) bool {
	info, err := rt.instanceInfo(r.Context())
	if err != nil {
		return false
	}
	// ok with an error means only the last-seen write failed.
	ok, _ := rt.instance.BindOrCheckToken(r.Context(), tokenID, info.InstanceID, clientIP(r))
	return ok
}
