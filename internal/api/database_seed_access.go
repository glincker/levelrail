package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// authorizeSeedSources checks the caller against every newly named seed source. Sources in resent were already
// saved: they never block the request, but a caller with access vouches for one that has no valid grant.
// It returns the sources to record with recordSeedGrants once the setting itself is saved.
func (rt *Router) authorizeSeedSources(w http.ResponseWriter, r *http.Request, appName string, changed, resent []string) ([]string, bool) {
	// ref: ab75a7288020
	var grants []string
	for _, source := range changed {
		if !rt.requireDBAction(w, r, dbauthz.ActionExport, source) {
			return nil, false
		}
		grants = append(grants, source)
	}
	for _, source := range resent {
		if rt.seedSourceAllowed(r.Context(), appName, source) {
			continue
		}
		if allowed, _ := rt.dbActionVerdict(r, dbauthz.ActionExport, source); allowed {
			grants = append(grants, source)
		}
	}
	return grants, true
}

func (rt *Router) recordSeedGrants(r *http.Request, appName string, sources []string) error {
	if len(sources) == 0 {
		return nil
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if err := rt.previewEnvironments.SaveDatabaseSeedGrant(r.Context(), store.DatabaseSeedGrant{
			AppName: appName, DatabaseName: source, PrincipalType: principalType, PrincipalID: principalID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// seedSourceAllowed decides at use, where a push has no caller. The app's own attached database needs no grant;
// any other source needs one whose principal still has access now. Any doubt refuses.
func (rt *Router) seedSourceAllowed(ctx context.Context, appName, source string) bool {
	if app, err := rt.apps.GetDesiredService(ctx, appName); err == nil && app.DatabaseAttachment != nil && app.DatabaseAttachment.DatabaseName == source {
		return true
	}
	g, err := rt.previewEnvironments.GetDatabaseSeedGrant(ctx, appName, source)
	if err != nil {
		if !errors.Is(err, store.ErrDatabaseSeedGrantNotFound) {
			rt.logger.Error("api: load database seed grant failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		}
		return false
	}
	// The same live owner check as a query watch: deleted, disabled, revoked and expired principals have no abilities.
	abilities, ok := rt.watchOwnerAbilities(ctx, store.DatabaseQueryWatch{PrincipalType: g.PrincipalType, PrincipalID: g.PrincipalID, DatabaseName: source})
	if !ok || rt.policies == nil {
		return false
	}
	resolver := &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}
	caller := dbauthz.Caller{PrincipalType: g.PrincipalType, PrincipalID: g.PrincipalID, Abilities: abilities}
	allowed, _, err := resolveImplied(ctx, resolver, caller, dbauthz.ResourcePrefix+source, dbauthz.ActionExport)
	return err == nil && allowed
}

func seedRefusedMessage(source string) string {
	return fmt.Sprintf("copying database %s is not approved: someone with access to it must save the seed setting of this app again", source)
}

func seedsFromParent(d spec.Database) bool {
	return d.EphemeralInPreviews && d.SeedFrom == spec.SeedFromLatest
}

// specSeedSources splits the databases seeded from their parent into newly named and already saved ones.
func specSeedSources(prev, next map[string]spec.Database) (changed, resent []string) {
	for key, d := range next {
		switch {
		case !seedsFromParent(d):
		case seedsFromParent(prev[key]):
			resent = append(resent, key)
		default:
			changed = append(changed, key)
		}
	}
	slices.Sort(changed)
	slices.Sort(resent)
	return changed, resent
}

// authorizeGitSourceSeeds covers seedFrom in the databases map; named is false when the request left that map out.
func (rt *Router) authorizeGitSourceSeeds(w http.ResponseWriter, r *http.Request, appName string, next map[string]spec.Database, named bool) ([]string, bool) {
	prev, err := rt.gitSources.GetGitSource(r.Context(), appName)
	if err != nil && !errors.Is(err, store.ErrGitSourceNotFound) {
		rt.internalError(w, "api: set git source: load seed sources failed", err, slog.String("name", appName))
		return nil, false
	}
	var saved map[string]spec.Database
	if err == nil {
		saved = prev.Databases
	}
	changed, resent := specSeedSources(saved, next)
	if !named {
		resent = nil
	}
	return rt.authorizeSeedSources(w, r, appName, changed, resent)
}
