package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// passkeyCountHook lets tests stand in for the library passkey count; nil in production.
var passkeyCountHook func(userID string) (int, error)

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
	roots, err := rt.rootIDs(ctx)
	if err != nil {
		return nil, err
	}
	for id, email := range roots {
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

// errRootPasskeyMissing marks a refusal because a root account has no passkey yet.
var errRootPasskeyMissing = errors.New("these root accounts have no passkey yet, register one first")

// settingWriteGuard is the one check every runtime setting writer and the env seed share.
func (rt *Router) settingWriteGuard(ctx context.Context, key, canonical string) error {
	if err := sshGuardSettingGuard(ctx, key); err != nil {
		return err
	}
	if key == runtimesettings.KeyIngressLANDomain {
		return rt.lanDomainGuard(ctx, canonical)
	}
	if key != runtimesettings.KeyRequirePasskeyForRoot || canonical != "true" {
		return nil
	}
	missing, err := rt.rootsWithoutPasskey(ctx)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", errRootPasskeyMissing, strings.Join(missing, ", "))
	}
	return nil
}

// refuseRootPasskeyEnable blocks turning the rule on while a root account would be locked out.
func (rt *Router) refuseRootPasskeyEnable(w http.ResponseWriter, r *http.Request, key string, value []byte) bool {
	if key != runtimesettings.KeyRequirePasskeyForRoot {
		return false
	}
	var on bool
	if err := json.Unmarshal(value, &on); err != nil || !on {
		return false
	}
	err := rt.settingWriteGuard(r.Context(), key, "true")
	if err == nil {
		return false
	}
	if !errors.Is(err, errRootPasskeyMissing) {
		rt.internalError(w, "api: root passkey check", err)
		return true
	}
	writeCodedError(w, http.StatusConflict, errCodeRootPasskeyMissing, err.Error())
	return true
}

// rootPasskeyHeld reports whether this request must be refused because a root user has no passkey.
func (rt *Router) rootPasskeyHeld(w http.ResponseWriter, r *http.Request, userID string) bool {
	ctx := r.Context()
	if !rt.rootPasskeyRequired(ctx) {
		return false
	}
	if passkeyLookupHook == nil && (rt.mfaLib == nil || rt.mfaLib.mfa == nil || !rt.mfaLib.mfa.PasskeysAvailable()) {
		rt.logger.Warn("api: passkeys unavailable on this instance, root passkey rule not enforced")
		return false
	}
	if rt.runtimeSettings.Source(ctx, runtimesettings.KeyRequirePasskeyForRoot) == runtimesettings.SourceEnv {
		// The env seed faces the same guard as the settings endpoint.
		if gerr := rt.settingWriteGuard(ctx, runtimesettings.KeyRequirePasskeyForRoot, "true"); gerr != nil {
			if errors.Is(gerr, errRootPasskeyMissing) {
				rt.logger.Warn("api: root passkey rule from the environment not enforced while a root account has no passkey")
				return false
			}
			rt.logger.Error("api: root passkey guard failed, refusing")
			writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
			return true
		}
	}
	roots, err := rt.rootIDs(ctx)
	if err != nil {
		rt.logger.Error("api: root list failed, refusing")
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return true
	}
	if _, root := roots[userID]; !root {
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

// rootIDs maps root-level user ids to emails and reports a user list failure, unlike adminIDs.
func (rt *Router) rootIDs(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if rt.auth == nil {
		return out, nil
	}
	if err := rt.sweepRoleGrants(ctx); err != nil {
		return nil, err
	}
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		if hasAbility(u.Abilities, AbilityRoot) {
			out[u.ID] = u.Email
		}
	}
	return out, nil
}

// refuseRootWithoutPasskey blocks giving root to a user with no passkey while the rule is on.
func (rt *Router) refuseRootWithoutPasskey(w http.ResponseWriter, r *http.Request, userID string, abilities []string) bool {
	if !hasAbility(abilities, AbilityRoot) || !rt.rootPasskeyRequired(r.Context()) {
		return false
	}
	ok, err := rt.hasPasskey(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: root passkey check", err)
		return true
	}
	if ok {
		return false
	}
	writeCodedError(w, http.StatusConflict, errCodeRootPasskeyMissing, "this user has no passkey: register one before granting root while passkeys are required for root")
	return true
}

// lastRootPasskey reports whether deleting passkeyID would leave a root user without one.
func (l *authLibMFA) lastRootPasskey(r *http.Request, userID string) bool {
	rt := l.rt
	if !rt.rootPasskeyRequired(r.Context()) {
		return false
	}
	roots, err := rt.rootIDs(r.Context())
	if err != nil {
		return true
	}
	if _, root := roots[userID]; !root {
		return false
	}
	if h := passkeyCountHook; h != nil {
		n, herr := h(userID)
		return herr != nil || n <= 1
	}
	keys, err := l.mfa.PasskeyList(r.Context(), userID)
	return err != nil || len(keys) <= 1
}
