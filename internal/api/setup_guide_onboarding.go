package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// setupGuideOnboarding is the caller's own flow state, or empty when the step does not apply:
// onboarding is switched off, or the caller has no account of their own (session link, agent token).
func (rt *Router) setupGuideOnboarding(r *http.Request) string {
	// ref: a0eaa9b957c7
	if _, pinned := rt.currentPinnedSession(r); pinned || !rt.onboardingEnabled(r) {
		return ""
	}
	userID, ok := rt.currentSessionUserID(r)
	if !ok {
		rec, found := r.Context().Value(tokenIdentityKey{}).(*store.APIToken)
		if !found || rec.AgentName != "" {
			return ""
		}
		userID = rec.OwnerUserID
	}
	db := rt.userOnboardingDB()
	if db == nil || userID == "" {
		return ""
	}
	o, err := db.GetUserOnboarding(r.Context(), userID)
	if err != nil {
		rt.logger.Warn("api: setup guide: onboarding state unavailable", slog.String("error", err.Error()))
		return ""
	}
	return string(o.State)
}
