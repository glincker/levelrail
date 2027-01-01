package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// passwordResetTokenTTL: upper end of the common 15-30 minute range,
// since this account holds AbilityRoot over real infrastructure.
const passwordResetTokenTTL = 30 * time.Minute

// passwordResetSendTimeout bounds handleForgotPassword's background
// send, so a hung SMTP/SES backend can't leak a goroutine indefinitely.
const passwordResetSendTimeout = 30 * time.Second

// forgotPasswordIPKey and forgotPasswordEmailKey are two independent
// budgets, both must allow a request through: per-email (so one email
// being probed from many IPs still gets capped) and per-IP alone (so
// one IP can't bypass the per-email cap by cycling through a list of
// known/guessed emails, which would otherwise turn this endpoint into
// an unmetered email-bombing relay against arbitrary accounts).
func forgotPasswordIPKey(r *http.Request) string {
	return "forgot-password-ip|" + clientIP(r)
}

func forgotPasswordEmailKey(r *http.Request, email string) string {
	return "forgot-password-email|" + clientIP(r) + "|" + email
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
}

// handleForgotPassword handles POST /api/v1/auth/forgot-password. The
// lookup and send run in a detached background goroutine after the
// response is already committed, so timing never reveals whether the
// email matched an account or whether the send succeeded.
func (rt *Router) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotPasswordRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Email == "" {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}

	ipKey := forgotPasswordIPKey(r)
	emailKey := forgotPasswordEmailKey(r, req.Email)
	okIP, retryAfterIP := rt.forgotPasswordByIP.allow(ipKey)
	okEmail, retryAfterEmail := rt.forgotPasswordByEmail.allow(emailKey)
	if !okIP || !okEmail {
		retryAfter := retryAfterIP
		if retryAfterEmail > retryAfter {
			retryAfter = retryAfterEmail
		}
		w.Header().Set("Retry-After", fmt.Sprintf("%.0f", retryAfter.Seconds()))
		writeError(w, http.StatusTooManyRequests, "too many requests, try again later")
		return
	}
	rt.forgotPasswordByIP.recordFailure(ipKey)
	rt.forgotPasswordByEmail.recordFailure(emailKey)

	go rt.requestLibPasswordReset(req.Email, clientIP(r))
	w.WriteHeader(http.StatusNoContent)
}

// passwordResetURL builds the link the reset email points at: absolute
// against the primary domain when one is set (an email client needs a
// clickable absolute link), a bare path otherwise. The token stays in the fragment.
func (rt *Router) passwordResetURL(ctx context.Context, token string) string {
	return rt.emailLinkBase(ctx) + "/reset-password#token=" + token
}

type resetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

// errInvalidOrExpiredResetToken covers every way a token can fail (not
// found, expired, used): distinguishing them isn't worth the complexity
// for a single-admin system with nothing to enumerate.
var errInvalidOrExpiredResetToken = errors.New("invalid or expired reset token")

// handleResetPassword handles POST /api/v1/auth/reset-password:
// unauthenticated by necessity, gated by possession of the token itself.
// Revokes every session with no exception, since the requester was never
// authenticated by one in the first place.
func (rt *Router) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	if !rt.allowTokenRedeem(w, r, "reset-password") {
		return
	}
	var req resetPasswordRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	if msg := rt.passwordProblem(r.Context(), "new password", req.NewPassword); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// The owner is read before the link is spent, so a refused password leaves it usable.
	owner, err := rt.libSessions.ResetTokenOwner(r.Context(), req.Token)
	if err != nil {
		rt.internalError(w, "api: reset password: token owner lookup failed", err)
		return
	}
	if owner != "" {
		user, err := rt.auth.GetUserByID(r.Context(), owner)
		if err != nil {
			rt.internalError(w, "api: reset password: load user failed", err)
			return
		}
		if msg := rt.passwordProblem(r.Context(), "new password", req.NewPassword, user.Email, user.DisplayName); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	rt.resetLibPassword(w, r, req)
}
