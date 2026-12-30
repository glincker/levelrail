package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type restoreOutcomeStore interface {
	ListRestoreOutcomes(ctx context.Context) ([]store.RestoreOutcome, error)
}

// restoreOutcomes returns finished restores and moves. A compose database restore
// is only recorded in the audit log. A failed read is logged and the rest kept.
func (rt *Router) restoreOutcomes(ctx context.Context, has attentionPresence) []store.RestoreOutcome {
	// ref: 994f7676b238
	warn := func(msg string, err error) {
		rt.logger.Warn("api: attention feed: "+msg, slog.String("error", err.Error()))
	}
	var out []store.RestoreOutcome
	st, ok := rt.apps.(restoreOutcomeStore)
	if ok && has.any("restore_history", "clone_restores", "volume_clone_restores", "app_volume_moves", "compose_stack_moves", "pitr_restore_history", "node_moves") {
		rows, err := st.ListRestoreOutcomes(ctx)
		if err != nil {
			warn("list restore outcomes failed", err)
		}
		out = rows
	}
	if rt.auditLog == nil || !has.any("compose_service_backups") {
		return out
	}
	entries, err := rt.auditLog.ListAuditEntries(ctx, maxBackupHistoryLimit, nil, store.AuditEntryFilter{Action: AuditActionComposeDBRestore})
	if err != nil {
		warn("list compose restores failed", err)
		return out
	}
	for _, e := range entries {
		var d struct {
			App     string `json:"app"`
			Service string `json:"service"`
			Outcome string `json:"outcome"`
		}
		if json.Unmarshal([]byte(e.Detail), &d) != nil || d.App == "" {
			continue
		}
		out = append(out, store.RestoreOutcome{Op: store.RestoreOpComposeDB, ID: e.ID, Resource: d.App, Part: d.Service, Status: d.Outcome, At: e.CreatedAt})
	}
	return out
}

// restoreFailedAttentionItems raises one item per restore or move whose latest run
// failed, for callers who can read the resource.
func (rt *Router) restoreFailedAttentionItems(r *http.Request, abilities []string, has attentionPresence, now time.Time) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	outcomes := rt.restoreOutcomes(ctx, has)
	if len(outcomes) == 0 {
		return nil
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	maxDays := 0
	if rt.runtimeSettings != nil {
		maxDays = rt.runtimeSettings.Int(ctx, runtimesettings.KeyRestoreFailureNoticeDays)
	}
	at := func(o store.RestoreOutcome) time.Time {
		t, _ := time.Parse(time.RFC3339Nano, o.At)
		return t
	}
	slices.SortStableFunc(outcomes, func(a, b store.RestoreOutcome) int { return at(b).Compare(at(a)) })

	appExists, dbExists := rt.restoreSubjectExists(ctx)
	dismissed := rt.attentionDismissals(r)
	seen := map[string]bool{}
	// Databases restored in place more recently than the row being read.
	restored := map[string]bool{}
	var items []attention.Item
	for _, o := range outcomes {
		if o.Op == store.RestoreOpDatabase && o.Status == store.BackupStatusSucceeded {
			restored[o.Resource] = true
		}
		group := strings.Join([]string{o.Op, o.Resource, o.Part}, ":")
		if o.Target != "" {
			// Each restore-as-new target is its own subject: success as C says nothing about B.
			group += ":" + o.Target
		}
		if seen[group] {
			continue
		}
		seen[group] = true
		// An unreadable time never ages out.
		t := at(o)
		if o.Status != store.BackupStatusFailed || (maxDays > 0 && !t.IsZero() && now.Sub(t) > time.Duration(maxDays)*24*time.Hour) {
			continue
		}
		if !restoreSubjectStored(o, appExists, dbExists) {
			continue
		}
		it, visible := restoreFailedItem(o, canSeeApp, canSeeDB)
		if !visible || (o.Op == store.RestoreOpClone && restored[o.Target]) {
			continue
		}
		if o.Op == store.RestoreOpClone && !dbExists(o.Resource) {
			// The source is gone; the new database is what is left to look at.
			it.Link = "/databases/" + url.PathEscape(o.Target)
		}
		it.ID = it.Kind + ":" + group + ":" + o.ID
		if !dismissed[it.ID] {
			items = append(items, it)
		}
	}
	return items
}

// restoreSubjectExists reports which apps (service or stack) and databases are
// still stored. A failed lookup says everything exists, so no warning is lost.
func (rt *Router) restoreSubjectExists(ctx context.Context) (appExists, dbExists func(string) bool) {
	lookup := func(names map[string]bool, err error, what string) func(string) bool {
		if err != nil {
			rt.logger.Warn("api: attention feed: list "+what+" failed", slog.String("error", err.Error()))
			return func(string) bool { return true }
		}
		return func(name string) bool { return names[name] }
	}
	apps := map[string]bool{}
	members, appErr := rt.serviceMembership(ctx)
	for _, m := range members {
		apps[m.Name], apps[m.AppID] = true, true
	}
	dbs := map[string]bool{}
	rows, dbErr := rt.databases.ListDesiredDatabases(ctx)
	for _, d := range rows {
		dbs[d.Name] = true
	}
	return lookup(apps, appErr, "apps"), lookup(dbs, dbErr, "databases")
}

// restoreSubjectStored reports whether the database or app a failure is about still exists.
func restoreSubjectStored(o store.RestoreOutcome, appExists, dbExists func(string) bool) bool {
	switch o.Op {
	case store.RestoreOpDatabase, store.RestoreOpPITR, store.RestoreOpDatabaseMove:
		return dbExists(o.Resource)
	case store.RestoreOpClone:
		return dbExists(o.Target)
	}
	return appExists(o.Resource)
}

// restoreFailedItem words one failure, and reports false when the caller may not see it.
func restoreFailedItem(o store.RestoreOutcome, canSeeApp, canSeeDB func(string) bool) (attention.Item, bool) {
	kind, subject, what, visible := attention.KindRestoreFailed, o.Resource, "", false
	appLink := "/apps/" + url.PathEscape(o.Resource)
	link := appLink
	switch o.Op {
	case store.RestoreOpDatabase:
		what, visible, link = "The last restore failed.", canSeeDB(o.Resource), "/databases/"+url.PathEscape(o.Resource)
	case store.RestoreOpPITR:
		what, visible, link = "The last point-in-time restore failed.", canSeeDB(o.Resource), "/databases/"+url.PathEscape(o.Resource)
	case store.RestoreOpDatabaseMove:
		kind, what, visible, link = attention.KindMoveFailed, "The last move to another server failed.", canSeeDB(o.Resource), "/databases/"+url.PathEscape(o.Resource)
	case store.RestoreOpClone:
		subject = o.Target
		what = "Restoring " + o.Resource + " as this new database failed, so it may be empty."
		visible, link = canSeeDB(o.Resource) && canSeeDB(o.Target), "/databases/"+url.PathEscape(o.Resource)
	case store.RestoreOpVolume:
		what, visible, link = "The last restore of volume "+o.Part+" failed.", canSeeApp(o.Resource), appLink+"/volumes"
	case store.RestoreOpVolumeClone:
		what, visible, link = "Restoring volume "+o.Part+" as a new volume failed.", canSeeApp(o.Resource), appLink+"/volumes"
	case store.RestoreOpComposeDB:
		what, visible = "The last database restore of service "+o.Part+" failed.", canSeeApp(o.Resource)
	case store.RestoreOpAppMove, store.RestoreOpComposeMove:
		kind, what, visible = attention.KindMoveFailed, "The last move to another server failed.", canSeeApp(o.Resource)
	}
	if !visible {
		return attention.Item{}, false
	}
	if reason := safeNoticeError(o.Error); reason != "" {
		what += " " + reason
	}
	it := feedItem(attention.Warning, kind, subject, what, map[string]string{"name": subject, "operation": o.Op, "volume": o.Part})
	it.Link, it.Class = link, attention.ClassIncident
	return it, true
}

// dismissRestoreFailedItem clears one failure the caller can currently see.
func (rt *Router) dismissRestoreFailedItem(w http.ResponseWriter, r *http.Request, userID, key string) {
	r = rt.withReadCaller(r)
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: dismiss restore failure: resolve caller abilities failed", err)
		return
	}
	items := rt.restoreFailedAttentionItems(r, abilities, rt.attentionPresence(r.Context()), time.Now())
	if !slices.ContainsFunc(items, func(it attention.Item) bool { return it.ID == key }) {
		writeError(w, http.StatusNotFound, "no such item")
		return
	}
	rt.saveDismissal(w, r, userID, key)
}
