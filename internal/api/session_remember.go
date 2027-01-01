package api

import (
	"net/http"
	"time"
)

const (
	sessionRememberStepUpApp = "session-remember"
	sessionRememberBodyLimit = 16 << 10
)

type sessionRememberRequest struct {
	stepUpProof
	Remember *bool `json:"remember"`
}

// handleRememberSession handles POST /api/v1/auth/session/remember: it turns
// "Keep me signed in" on or off for the caller's own session. Turning it on
// lengthens the session, so it needs a step-up proof.
func (rt *Router) handleRememberSession(w http.ResponseWriter, r *http.Request) {
	// ref: d7cc70426035
	sub, _, ok := rt.callerSessionStatus(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[sessionRememberRequest](w, r, sessionRememberBodyLimit)
	if !ok {
		return
	}
	if req.Remember == nil {
		writeError(w, http.StatusBadRequest, "remember (true or false) is required")
		return
	}
	on := *req.Remember
	ctx := r.Context()
	lim, err := rt.sessionLimits(ctx)
	if err != nil {
		rt.internalError(w, "api: remember session: read limits failed", err)
		return
	}
	if on {
		if !lim.remembers() {
			writeError(w, http.StatusConflict, "keep me signed in is turned off on this instance")
			return
		}
		if !rt.stepUpOwnerOnce(w, r, &req.stepUpProof, sessionRememberStepUpApp, "keep this device signed in", "keeping a session") {
			return
		}
	}
	act, err := rt.accessPolicy.GetSessionActivity(ctx, sub.sessionID)
	if err != nil {
		rt.internalError(w, "api: remember session: read activity failed", err)
		return
	}
	// Counted from the original sign-in, so toggling never buys a fresh window.
	ends := act.CreatedAt.Add(lim.lifetime(on))
	// Each order leaves the shorter limits in force if the second write fails.
	if on {
		err = rt.libSessions.SetSessionExpiry(ctx, sub.token, ends)
		if err == nil {
			err = rt.accessPolicy.SetSessionRemembered(ctx, sub.sessionID, sub.userID, time.Now())
		}
	} else {
		err = rt.accessPolicy.ClearSessionRemembered(ctx, sub.sessionID)
		if err == nil {
			err = rt.libSessions.SetSessionExpiry(ctx, sub.token, ends)
		}
	}
	if err != nil {
		rt.internalError(w, "api: remember session failed", err)
		return
	}
	setSessionCookie(w, r, sub.token, ends)
	state := "off"
	if on {
		state = "on"
	}
	rt.recordAccountActionDetail(r, sub.userID, true, accountEventSessionRemember, http.StatusOK,
		state+", ends "+ends.UTC().Format(time.RFC3339))
	if _, after, ok := rt.callerSessionStatus(w, r); ok {
		writeJSON(w, http.StatusOK, after)
	}
}
