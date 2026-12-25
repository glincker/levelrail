package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// msgNameUnavailable never says which kind of resource holds the name, so it is no cross-tenant existence oracle.
const msgNameUnavailable = "name is not available"

// nameTakenByOtherKind reports whether name is held by an app, database or compose stack other
// than own, plus a parked deleted resource of another kind when includeParked is set. Built-in alerts hold
// their resource name against new apps; a restore passes includeParked false, so an old app comes back.
func (rt *Router) nameTakenByOtherKind(ctx context.Context, name string, own store.NameKind, includeParked bool) (bool, error) {
	if own == store.NameKindApp && includeParked && name == alerting.DefaultRuleResource {
		return true, nil
	}
	// Only databases ask here for new names alone; an app that exists is stopped by the store guard instead.
	if own == store.NameKindDatabase && includeParked {
		if container, volume := rt.orphanReaper.HeldName(ctx, own, name); container || volume {
			return true, nil
		}
	}
	if own != store.NameKindApp && rt.apps != nil {
		if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrServiceNotFound) {
			return false, err
		}
	}
	if own != store.NameKindDatabase && rt.databases != nil {
		if _, err := rt.databases.GetDesiredDatabase(ctx, name); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrDatabaseNotFound) {
			return false, err
		}
	}
	// Managed and external databases share one namespace.
	if own == store.NameKindDatabase && rt.externalDatabases != nil {
		if _, err := rt.externalDatabases.GetExternalDatabase(ctx, name); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrExternalDatabaseNotFound) {
			return false, err
		}
	}
	if own != store.NameKindStack {
		if _, err := rt.composeMembers(ctx, name); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrServiceNotFound) {
			return false, err
		}
	}
	if !includeParked || rt.recentlyDeleted() == nil {
		return false, nil
	}
	parkedKind := store.RecentlyDeletedApp
	if own == store.NameKindApp {
		parkedKind = store.RecentlyDeletedDatabase
	}
	if _, err := rt.liveDeleted(ctx, parkedKind, name); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrRecentlyDeletedNotFound) {
		// A store error keeps the name reserved, like deletedNameReserved.
		return true, nil
	}
	return false, nil
}

// databaseCanSee is the caller's database visibility; it fails closed, so an unresolved scope sees nothing.
func (rt *Router) databaseCanSee(r *http.Request) func(string) bool {
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return func(string) bool { return false }
	}
	return canSee
}

// visibleOrGeneric keeps a helpful message only when canSee shows the database it names; a nil
// canSee sees nothing, so an unset filter fails closed.
func visibleOrGeneric(canSee func(string) bool, msg, name string) string {
	if canSee == nil || !canSee(name) {
		return msgNameUnavailable
	}
	return msg
}

// writeDatabaseNameTaken answers 409 for a taken database name. The helpful text is only for a
// caller who can see that database; anyone else gets the generic one, so status and body match.
func (rt *Router) writeDatabaseNameTaken(w http.ResponseWriter, r *http.Request, msg, name string) {
	writeError(w, http.StatusConflict, visibleOrGeneric(rt.databaseCanSee(r), msg, name))
}
