package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	errCodePasskeyEnrollmentRequired = "passkey_enrollment_required"
	errCodeRootPasskeyMissing        = "root_passkey_missing"
)

func (rt *Router) rootPasskeyRequired(ctx context.Context) bool {
	return rt.runtimeSettings != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyRequirePasskeyForRoot)
}

// passkeyLookupHook lets tests stand in for the library passkey list; nil in production.
var passkeyLookupHook func(userID string) bool

// hasPasskey reports whether the user registered at least one passkey.
func (rt *Router) hasPasskey(ctx context.Context, userID string) (bool, error) {
	if h := passkeyLookupHook; h != nil {
		return h(userID), nil
	}
	if rt.mfaLib == nil || rt.mfaLib.mfa == nil || !rt.mfaLib.mfa.PasskeysAvailable() {
		return false, nil
	}
	keys, err := rt.mfaLib.mfa.PasskeyList(ctx, userID)
	if errors.Is(err, authengine.ErrNotMapped) {
		return false, nil
	}
	return len(keys) > 0, err
}

// rootsWithoutPasskey returns the sorted emails of root accounts that have no passkey.
func (rt *Router) rootsWithoutPasskey(ctx context.Context) ([]string, error) {
	var missing []string
	for id, email := range rt.adminIDs(ctx) {
		ok, err := rt.hasPasskey(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			missing = append(missing, email)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

// refuseRootPasskeyEnable blocks turning the rule on while a root account would be locked out.
func (rt *Router) refuseRootPasskeyEnable(w http.ResponseWriter, r *http.Request, key string, value []byte) bool {
	if key != runtimesettings.KeyRequirePasskeyForRoot || strings.TrimSpace(string(value)) != "true" {
		return false
	}
	missing, err := rt.rootsWithoutPasskey(r.Context())
	if err != nil {
		rt.internalError(w, "api: root passkey check", err)
		return true
	}
	if len(missing) == 0 {
		return false
	}
	writeCodedError(w, http.StatusConflict, errCodeRootPasskeyMissing,
		"these root accounts have no passkey yet, register one first: "+strings.Join(missing, ", "))
	return true
}

// rootPasskeyHeld reports whether this request must be refused because a root user has no passkey.
func (rt *Router) rootPasskeyHeld(w http.ResponseWriter, r *http.Request, userID string) bool {
	ctx := r.Context()
	if !rt.rootPasskeyRequired(ctx) {
		return false
	}
	if _, root := rt.adminIDs(ctx)[userID]; !root {
		return false
	}
	ok, err := rt.hasPasskey(ctx, userID)
	if err != nil {
		rt.logger.Error("api: passkey lookup failed, refusing")
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return true
	}
	if ok {
		return false
	}
	writeCodedError(w, http.StatusForbidden, errCodePasskeyEnrollmentRequired,
		"root accounts must register a passkey: add one under Settings, Account")
	return true
}
