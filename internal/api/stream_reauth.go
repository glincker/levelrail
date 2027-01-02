package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

// streamRecheckInterval is how often a long-lived stream re-evaluates its
// caller. It is a var so tests can shorten it.
var streamRecheckInterval = 30 * time.Second

// stillAuthorized re-runs the route gate for an already-authenticated
// stream: session or token still valid, and the ability plus IAM policies
// still allow the resource. It fails closed on any lookup error.
func (rt *Router) stillAuthorized(ctx context.Context, r *http.Request, required, resource string) bool {
	principalType, principalID, abilities, err := rt.resolveCaller(ctx, r)
	if err != nil {
		if !errors.Is(err, errCallerGone) {
			rt.logger.Warn("api: stream re-authorization lookup failed", slog.String("error", err.Error()))
		}
		return false
	}
	policies, err := rt.principalPolicies(ctx, principalType, principalID)
	if err != nil {
		rt.logger.Warn("api: stream re-authorization policy lookup failed", slog.String("error", err.Error()))
		return false
	}
	allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, principalType, principalID, abilities, policies, required, resource)
	if err != nil {
		rt.logger.Warn("api: stream re-authorization environment lookup failed", slog.String("error", err.Error()))
		return false
	}
	return allowed && !hidden
}

// principalPolicies is the caller's attached policies; a token also carries its owner's
// Deny statements. An owner Allow is left out so it cannot widen the token.
func (rt *Router) principalPolicies(ctx context.Context, principalType, principalID string) ([]store.Policy, error) {
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, principalType, principalID)
	if err != nil || principalType != store.PrincipalTypeToken {
		return policies, err
	}
	ownerID, err := rt.tokenOwnerID(ctx, principalID)
	if err != nil || ownerID == "" {
		return policies, err
	}
	owner, err := rt.policies.ListPoliciesForPrincipal(ctx, store.PrincipalTypeUser, ownerID)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(policies)
	for _, p := range owner {
		doc, derr := parseDocumentCached(p.Document)
		if derr != nil {
			continue
		}
		var deny Document
		for _, s := range doc.Statement {
			if s.Effect == EffectDeny {
				deny.Statement = append(deny.Statement, s)
			}
		}
		if len(deny.Statement) == 0 {
			continue
		}
		raw, merr := json.Marshal(deny)
		if merr != nil {
			return nil, fmt.Errorf("api: encode owner policy %q: %w", p.ID, merr)
		}
		p.Document = string(raw)
		out = append(out, p)
	}
	return out, nil
}

// tokenOwnerID is the owning user of a token from either token table, empty when it has none.
func (rt *Router) tokenOwnerID(ctx context.Context, tokenID string) (string, error) {
	if rt.tokens != nil {
		rec, err := rt.tokens.GetAPITokenByID(ctx, tokenID)
		if err == nil {
			return rec.OwnerUserID, nil
		}
		if !errors.Is(err, store.ErrAPITokenNotFound) {
			return "", fmt.Errorf("api: load token %q: %w", tokenID, err)
		}
	}
	if rt.authLib.tokens == nil {
		return "", nil
	}
	lib, err := rt.authLib.tokens.GetToken(ctx, tokenID)
	if errors.Is(err, authengine.ErrTokenUnknown) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("api: load library token %q: %w", tokenID, err)
	}
	return lib.OwnerLegacyID, nil
}

var errCallerGone = errors.New("caller is no longer valid")

func (rt *Router) resolveCaller(ctx context.Context, r *http.Request) (principalType, principalID string, abilities []string, err error) {
	// The sampler holds no credential to re-check.
	if v, ok := attentionViewerFrom(r.Context()); ok {
		return v.principalType, v.principalID, v.abilities, nil
	}
	if userID, ok := rt.currentSessionUserID(r); ok {
		if gerr := rt.expireRoleGrantsCtx(ctx, userID); gerr != nil {
			return "", "", nil, fmt.Errorf("expire role grants: %w", gerr)
		}
		user, uerr := rt.auth.GetUserByID(ctx, userID)
		if errors.Is(uerr, store.ErrUserNotFound) {
			return "", "", nil, errCallerGone
		}
		if uerr != nil {
			return "", "", nil, fmt.Errorf("load session user: %w", uerr)
		}
		return store.PrincipalTypeUser, userID, user.Abilities, nil
	}
	// r's own context may be done by now, so the re-check runs on ctx.
	if pinned, ok := rt.currentPinnedSession(r.WithContext(ctx)); ok {
		return store.PrincipalTypeToken, pinned.userID, pinned.pinnedAbilities, nil
	}
	token, ok := bearerToken(r)
	if !ok {
		return "", "", nil, errCallerGone
	}
	rec, terr := rt.lookupBearerToken(ctx, token)
	if errors.Is(terr, store.ErrAPITokenNotFound) {
		return "", "", nil, errCallerGone
	}
	if terr != nil {
		return "", "", nil, fmt.Errorf("load token: %w", terr)
	}
	if rec.RevokedAt != nil || (rec.ExpiresAt != nil && time.Now().After(*rec.ExpiresAt)) {
		return "", "", nil, errCallerGone
	}
	if gone, oerr := rt.tokenOwnerGone(ctx, rec); oerr != nil {
		return "", "", nil, fmt.Errorf("check token owner: %w", oerr)
	} else if gone {
		return "", "", nil, errCallerGone
	}
	abilities = rec.Abilities
	if rec.OwnerUserID != "" {
		abilities = rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities)
	}
	return store.PrincipalTypeToken, rec.ID, abilities, nil
}

// freshCaller is r without the per-request auth answers, for streams that resolve their caller again after opening.
func freshCaller(r *http.Request) *http.Request {
	return r.WithContext(authMemoBypass(withoutProjectAccessMemo(r.Context())))
}

// ownedAppsOnly refuses an app with no known owner unless the caller reads every team, as in changeFilter.allows.
func ownedAppsOnly(scope *resourceScope, allowed func(string) bool) func(string) bool {
	return func(app string) bool {
		if scope.teams != nil && scope.appOwner[app] == nil && !scope.teams.allTeams {
			return false
		}
		return allowed(app)
	}
}

// watchAuthorization re-checks r's caller every streamRecheckInterval and
// calls revoked once when the gate stops passing. The returned stop ends
// the watcher and must be called when the stream ends.
func (rt *Router) watchAuthorization(r *http.Request, required string, resourceFn func(*http.Request) string, revoked func()) (stop func()) {
	resource := resourceFn(r)
	return rt.watchGate(r, revoked, func(ctx context.Context, probe *http.Request) bool {
		return rt.stillAuthorized(ctx, probe, required, resource)
	})
}

// watchGate runs allowed on the recheck interval and calls revoked once when
// it fails. The returned stop ends the watcher.
func (rt *Router) watchGate(r *http.Request, revoked func(), allowed func(context.Context, *http.Request) bool) (stop func()) {
	revoked = sync.OnceFunc(revoked)
	stopLib := rt.watchLibSession(r, revoked)
	probe := r.Clone(rt.withStreamSession(authMemoBypass(context.WithoutCancel(r.Context())), r))
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(streamRecheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if !allowed(probe.Context(), probe) {
					revoked()
					return
				}
			}
		}
	}()
	return func() {
		stopLib()
		select {
		case <-done:
		default:
			close(done)
		}
	}
}

type streamSessionKey struct{}

// withStreamSession pins a stream's re-checks to the session id it opened
// with, so they do not depend on the cookie staying the same.
func (rt *Router) withStreamSession(ctx context.Context, r *http.Request) context.Context {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ctx
	}
	sid, ok := rt.sessionIDOf(c.Value)
	if !ok {
		return ctx
	}
	return context.WithValue(ctx, streamSessionKey{}, sid)
}

func streamSessionFrom(ctx context.Context) (string, bool) {
	sid, ok := ctx.Value(streamSessionKey{}).(string)
	return sid, ok
}

// liveSessionUser is the user of a live session, none when it cannot be checked.
func (rt *Router) liveSessionUser(ctx context.Context, sessionID string) (string, bool) {
	userID, ok, err := rt.libSessions.LiveSession(ctx, sessionID)
	if err != nil {
		rt.logger.Warn("api: stream session check failed", slog.String("error", err.Error()))
		return "", false
	}
	return userID, ok
}

// withStreamReauth wraps a read-tier streaming handler so its request
// context is cancelled as soon as the caller loses read access mid-stream.
// Terminals and tunnels watch their own, stronger gate directly.
func (rt *Router) withStreamReauth(resourceFn func(*http.Request) string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rt.serveWatchedStream(w, r, rt.readStreamGate(r, resourceFn(r)), next)
	}
}

// withRootStreamReauth is withStreamReauth for a fleet wide stream behind requireAbility(AbilityRoot).
func (rt *Router) withRootStreamReauth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rt.serveWatchedStream(w, r, func(ctx context.Context, probe *http.Request) bool {
			required := AbilityRoot
			// The route gate decides a demo visitor's root reads as plain reads, so the recheck does too.
			if pt, pid, _, err := rt.resolveCaller(ctx, probe); err == nil && rt.demoElevates(ctx, pt, pid) {
				required = AbilityRead
			}
			return rt.stillAuthorized(ctx, probe, required, "")
		}, next)
	}
}

func (rt *Router) serveWatchedStream(w http.ResponseWriter, r *http.Request, allowed func(context.Context, *http.Request) bool, next http.HandlerFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := rt.watchGate(r, cancel, allowed)
	defer stop()
	next(w, r.WithContext(ctx))
}

// readStreamGate is the recheck for a streaming route. Scoped pipeline runs keep
// their route's extra rules: instance stays root, and no environment limit.
func (rt *Router) readStreamGate(r *http.Request, resource string) func(context.Context, *http.Request) bool {
	owner := r.PathValue("name")
	required := AbilityRead
	if owner == store.InstancePipelineOwner() {
		required = AbilityRoot
	}
	scoped := store.IsReservedPipelineOwner(owner)
	return func(ctx context.Context, probe *http.Request) bool {
		return rt.stillAuthorized(ctx, probe, required, resource) && (!scoped || rt.stillUnrestricted(ctx, probe))
	}
}
