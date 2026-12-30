package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/store"
)

// A threshold rule may watch a database the URL app links, stored as "database:<name>".

// databaseScopedRule reports whether rule watches a database and belongs to this app.
// A rule with no owner belongs to no app; an owner keeps its rule after unlinking.
func databaseScopedRule(app string, rule alerting.Rule) bool {
	// ref: 557fda3df51f
	return strings.HasPrefix(rule.ResourceID, dbauthz.ResourcePrefix) && rule.Kind == alerting.KindThreshold &&
		app != "" && rule.OwnerApp == app
}

// databaseAlertScope authorizes a "database:<name>" scope. It writes the response on refusal,
// and an unlinked database answers like an unknown one.
func (rt *Router) databaseAlertScope(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, db string) (string, bool) {
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown database"), databaseRef(db)) {
		return "", false
	}
	if db == "" || !slices.Contains(svc.DatabaseRefs(), db) {
		writeError(w, http.StatusBadRequest, "unknown database")
		return "", false
	}
	return dbstats.ResourceID(db), true
}

// authorizeStoredDatabaseRule hides an existing database rule from a caller who cannot read the database.
func (rt *Router) authorizeStoredDatabaseRule(w http.ResponseWriter, r *http.Request, rule alerting.Rule) bool {
	db, ok := strings.CutPrefix(rule.ResourceID, dbauthz.ResourcePrefix)
	if !ok {
		return true
	}
	return rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "alert rule not found"), databaseRef(db))
}

// databaseScopedAlertRules returns the database rules this app owns whose database the caller may read.
func (rt *Router) databaseScopedAlertRules(r *http.Request, app string) ([]alerting.Rule, error) {
	owned, err := rt.alertRules.ListRulesByOwnerApp(r.Context(), app)
	if err != nil || len(owned) == 0 {
		return nil, err
	}
	readable, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		return nil, err
	}
	var out []alerting.Rule
	for _, rl := range owned {
		if !databaseScopedRule(app, rl) {
			continue
		}
		ok, err := readable(databaseRef(strings.TrimPrefix(rl.ResourceID, dbauthz.ResourcePrefix)))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, rl)
		}
	}
	return out, nil
}
