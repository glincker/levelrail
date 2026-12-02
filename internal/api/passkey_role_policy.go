package api

import (
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// roleNeedsPasskey reports whether abilities map to a curated role listed in required.
func roleNeedsPasskey(abilities, required []string) bool {
	if len(required) == 0 {
		return false
	}
	name, ok := roleForAbilities(abilities)
	return ok && slices.Contains(required, name)
}

// rolePasskeyHeld refuses a user whose curated role requires a passkey and who has none.
func (rt *Router) rolePasskeyHeld(w http.ResponseWriter, r *http.Request, userID string) bool {
	ctx := r.Context()
	if rt.runtimeSettings == nil || rt.auth == nil {
		return false
	}
	required := rt.runtimeSettings.List(ctx, runtimesettings.KeyPasskeyRequiredRoles)
	if len(required) == 0 {
		return false
	}
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		rt.logger.Error("api: role passkey user list failed, refusing")
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return true
	}
	for _, u := range users {
		if u.ID != userID {
			continue
		}
		if !roleNeedsPasskey(u.Abilities, required) {
			return false
		}
		ok, err := rt.hasPasskey(ctx, userID)
		if err != nil {
			rt.logger.Error("api: role passkey lookup failed, refusing")
			writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
			return true
		}
		if ok {
			return false
		}
		writeCodedError(w, http.StatusForbidden, errCodePasskeyEnrollmentRequired,
			"your role requires a passkey: add one under Settings, Account")
		return true
	}
	return false
}
