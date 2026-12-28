package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	stepUpActionHubCritical = "hub_critical"
	// hostStepUpID is the provider name of root changes to the server itself.
	hostStepUpID = "host"

	// hubStepUpOTPHeader carries a TOTP code for token and CLI callers.
	hubStepUpOTPHeader = "X-Levelrail-Step-Up-OTP"

	hubStepUpRequiredCode    = "step_up_required"
	hubStepUpUnavailableCode = "step_up_unavailable"

	defaultHubBulkStepUpThreshold = 25
)

type hubStepUpBody struct {
	Error    string `json:"error"`
	Code     string `json:"code"`
	Action   string `json:"action"`
	Provider string `json:"provider"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"message,omitempty"`
}

func writeHubStepUp(w http.ResponseWriter, code, provider, reason, msg string) {
	// ref: f1d5e06997ab
	writeJSON(w, http.StatusForbidden, hubStepUpBody{Error: code, Code: code, Action: stepUpActionHubCritical, Provider: provider, Reason: reason, Message: msg})
}

// hubBulkNeedsStepUp reports whether a single request touching n objects crosses
// the live bulk threshold, so bulk hub writes can be treated as critical.
func (rt *Router) hubBulkNeedsStepUp(ctx context.Context, n int) bool {
	return n >= rt.settingInt(ctx, runtimesettings.KeyCloudflareBulkStepUpThreshold, defaultHubBulkStepUpThreshold)
}

// requireHubStepUp gates a critical hub action for any provider. Callers skip it
// for dry runs. There is no exception for root tokens: every caller needs a
// grant or a fresh authenticator code, and false means a response was written.
func (rt *Router) requireHubStepUp(w http.ResponseWriter, r *http.Request, provider string, critical bool, reason string) bool { //nolint:unparam // provider-neutral gate, Cloudflare is the first hub
	if !critical {
		return true
	}
	if _, pinned := rt.currentPinnedSession(r); pinned {
		writeHubStepUp(w, errCodeStepUpSessionOnly, provider, reason, "a session link cannot confirm this change")
		return false
	}
	userID, token := "", ""
	if uid, ok := rt.currentSessionUserID(r); ok {
		userID = uid
		if c, err := r.Cookie(sessionCookieName); err == nil {
			token = c.Value
		}
		if _, granted := rt.envProtect.grants.check(token, userID, stepUpActionHubCritical, provider, time.Now()); granted {
			return true
		}
	} else if uid, ok := rt.hubStepUpTokenOwner(r); ok {
		userID = uid
	} else {
		writeHubStepUp(w, hubStepUpUnavailableCode, provider, reason, "this change needs a token that belongs to a user with an authenticator app")
		return false
	}
	otp := strings.TrimSpace(r.Header.Get(hubStepUpOTPHeader))
	if otp == "" {
		writeHubStepUp(w, hubStepUpRequiredCode, provider, reason, "")
		return false
	}
	return rt.verifyHubOTP(w, r, userID, provider, reason, otp)
}

func (rt *Router) hubStepUpTokenOwner(r *http.Request) (string, bool) {
	raw, ok := bearerToken(r)
	if !ok {
		return "", false
	}
	rec, err := rt.lookupBearerToken(r.Context(), raw)
	if err != nil || rec.OwnerUserID == "" {
		return "", false
	}
	if gone, gerr := rt.tokenOwnerGone(r.Context(), rec); gerr != nil || gone {
		return "", false
	}
	return rec.OwnerUserID, true
}

// verifyHubOTP checks a TOTP code through the shared limiter and second-factor check.
func (rt *Router) verifyHubOTP(w http.ResponseWriter, r *http.Request, userID, provider, reason, otp string) bool {
	enrolled, err := rt.totpEnabled(r.Context(), userID)
	if err != nil || !enrolled {
		writeHubStepUp(w, hubStepUpUnavailableCode, provider, reason, "turn on an authenticator app for this account to confirm critical changes")
		return false
	}
	if err := rt.stepUpAllowed(r, userID); err != nil {
		writeStepUpError(w, err)
		return false
	}
	err = rt.mfaLib.mfa.CheckSecondFactor(r.Context(), userID, otp, "", r.UserAgent(), clientIP(r))
	var locked *authengine.LockedError
	if errors.As(err, &locked) {
		writeStepUpError(w, &stepUpLockedError{retryAfter: locked.RetryAfter})
		return false
	}
	rt.recordStepUp(r, userID, err == nil)
	rt.auditStepUp(r.Context(), r, userID, err == nil)
	if err != nil {
		writeStepUpError(w, errStepUpInvalid)
		return false
	}
	return true
}
