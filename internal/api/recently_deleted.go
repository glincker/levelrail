package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/secrets"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const recentlyDeletedSweepEvery = time.Hour

// recentlyDeletedStore is the undo-window table; the real store implements it.
type recentlyDeletedStore interface {
	AddRecentlyDeleted(ctx context.Context, e store.RecentlyDeleted) error
	ListRecentlyDeleted(ctx context.Context) ([]store.RecentlyDeleted, error)
	GetRecentlyDeleted(ctx context.Context, kind, name string) (store.RecentlyDeleted, error)
	DeleteRecentlyDeleted(ctx context.Context, kind, name string) error
	PurgeRecentlyDeleted(ctx context.Context, cutoff time.Time) (int, error)
}

func (rt *Router) recentlyDeleted() recentlyDeletedStore {
	st, _ := rt.apps.(recentlyDeletedStore)
	return st
}

func (rt *Router) recentlyDeletedWindow(ctx context.Context) time.Duration {
	days := rt.runtimeSettings.Int(ctx, runtimesettings.KeyRetentionRecentlyDeletedDays)
	return time.Duration(days) * 24 * time.Hour
}

// lastBackupRef is the newest successful backup of a database, as JSON for the undo entry; "" when none.
func (rt *Router) lastBackupRef(ctx context.Context, database string) string {
	if rt.backupHistory == nil {
		return ""
	}
	rows, err := rt.backupHistory.ListBackupHistory(ctx, database, 20, nil)
	if err != nil {
		return ""
	}
	for _, h := range rows {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		b, err := json.Marshal(map[string]string{"id": h.ID, "target_id": h.TargetID, "object_key": h.ObjectKey})
		if err != nil {
			return ""
		}
		return string(b)
	}
	return ""
}

// rememberDeleted keeps a snapshot for the undo window. Failures are logged:
// the delete itself already happened and must not be reported as failed.
func (rt *Router) rememberDeleted(ctx context.Context, r *http.Request, kind, name string, snapshot any, lastBackup string) {
	st := rt.recentlyDeleted()
	if st == nil || rt.recentlyDeletedWindow(ctx) <= 0 {
		return
	}
	e, ok := rt.deletedEntry(r, kind, name, snapshot, lastBackup)
	if !ok {
		return
	}
	if err := st.AddRecentlyDeleted(ctx, e); err != nil {
		rt.logger.Warn("api: undo window save failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	if p, ok := st.(databaseSettingsParker); ok && kind == store.RecentlyDeletedDatabase {
		if err := p.ParkDatabaseNameSettings(ctx, name); err != nil {
			rt.logger.Warn("api: undo window: park database settings failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}
}

// databaseSettingsParker keeps a deleted database's TLS, scope and logins in its undo entry,
// so a new database of the same name cannot inherit them.
type databaseSettingsParker interface {
	ParkDatabaseNameSettings(ctx context.Context, name string) error
	RestoreDatabaseNameSettings(ctx context.Context, name, snapshot string) error
	DropDatabaseNameSettings(ctx context.Context, name, snapshot string) error
}

// deletedEntry builds the undo row for a snapshot; false when it cannot be encoded.
func (rt *Router) deletedEntry(r *http.Request, kind, name string, snapshot any, lastBackup string) (store.RecentlyDeleted, bool) {
	b, err := json.Marshal(snapshot)
	if err != nil {
		rt.logger.Warn("api: undo window snapshot failed", slog.String("name", name), slog.String("error", err.Error()))
		return store.RecentlyDeleted{}, false
	}
	_, _, by, _ := rt.currentActor(r)
	return store.RecentlyDeleted{Kind: kind, Name: name, Snapshot: string(b), LastBackup: lastBackup, DeletedBy: by}, true
}

// liveDeleted is GetRecentlyDeleted that treats a row past the window as gone, so a name is not
// held past it. An expired row is purged on the spot, with its kept history.
func (rt *Router) liveDeleted(ctx context.Context, kind, name string) (store.RecentlyDeleted, error) {
	st := rt.recentlyDeleted()
	if st == nil {
		return store.RecentlyDeleted{}, store.ErrRecentlyDeletedNotFound
	}
	window := rt.recentlyDeletedWindow(ctx)
	e, err := st.GetRecentlyDeleted(ctx, kind, name)
	if err != nil {
		return store.RecentlyDeleted{}, err
	}
	if window <= 0 || !e.DeletedAt.Add(window).After(time.Now()) {
		// A failed purge keeps the name reserved: its webhook and data are still there.
		began := time.Now()
		cutoff := began.Add(-window)
		gone := rt.expiredDeletedApps(ctx, st, cutoff)
		if _, perr := st.PurgeRecentlyDeleted(ctx, cutoff); perr != nil {
			rt.logger.Warn("api: purge expired undo rows failed", slog.String("error", perr.Error()))
			return store.RecentlyDeleted{}, perr
		}
		rt.forgetAppMutes(ctx, began, gone...)
		rt.forgetDeployChecks(gone...)
		return store.RecentlyDeleted{}, store.ErrRecentlyDeletedNotFound
	}
	return e, nil
}

// expiredDeletedApps names the apps a purge at cutoff ends for good. A live app of the same name keeps its mutes.
func (rt *Router) expiredDeletedApps(ctx context.Context, st recentlyDeletedStore, cutoff time.Time) []string {
	all, err := st.ListRecentlyDeleted(ctx)
	if err != nil {
		rt.logger.Warn("api: list expired deleted apps failed", slog.String("error", err.Error()))
		return nil
	}
	var out []string
	for _, e := range all {
		if e.Kind == store.RecentlyDeletedApp && e.DeletedAt.Before(cutoff) && rt.appGone(ctx, e.Name) {
			out = append(out, e.Name)
		}
	}
	return out
}

func (rt *Router) appGone(ctx context.Context, name string) bool {
	_, err := rt.apps.GetDesiredService(ctx, name)
	return errors.Is(err, store.ErrServiceNotFound)
}

type recentlyDeletedResource struct {
	Kind       string          `json:"kind"`
	Name       string          `json:"name"`
	DeletedAt  time.Time       `json:"deleted_at"`
	ExpiresAt  time.Time       `json:"expires_at"`
	DeletedBy  string          `json:"deleted_by,omitempty"`
	LastBackup json.RawMessage `json:"last_backup,omitempty"`
}

// handleListRecentlyDeleted handles GET /api/v1/recently-deleted.
func (rt *Router) handleListRecentlyDeleted(w http.ResponseWriter, r *http.Request) {
	st := rt.recentlyDeleted()
	if st == nil {
		writeJSON(w, http.StatusOK, []recentlyDeletedResource{})
		return
	}
	rows, err := st.ListRecentlyDeleted(r.Context())
	if err != nil {
		rt.internalError(w, "api: list recently deleted", err)
		return
	}
	window := rt.recentlyDeletedWindow(r.Context())
	out := make([]recentlyDeletedResource, 0, len(rows))
	for _, e := range rows {
		if !rt.deletedVisibleToCaller(r, e) {
			continue
		}
		res := recentlyDeletedResource{Kind: e.Kind, Name: e.Name, DeletedAt: e.DeletedAt, ExpiresAt: e.DeletedAt.Add(window), DeletedBy: e.DeletedBy}
		if e.LastBackup != "" {
			res.LastBackup = json.RawMessage(e.LastBackup)
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRestoreRecentlyDeleted handles POST /api/v1/recently-deleted/{kind}/{name}/restore.
// It recreates the config and the app's secret values; the function KV token is not restored (mint a new one; its data is kept).
func (rt *Router) handleRestoreRecentlyDeleted(w http.ResponseWriter, r *http.Request) {
	kind, name := r.PathValue("kind"), r.PathValue("name")
	var restoredNeeds []string
	st := rt.recentlyDeleted()
	if st == nil || (kind != store.RecentlyDeletedApp && kind != store.RecentlyDeletedDatabase) {
		writeError(w, http.StatusNotFound, "nothing to restore")
		return
	}
	e, err := rt.liveDeleted(r.Context(), kind, name)
	if errors.Is(err, store.ErrRecentlyDeletedNotFound) {
		writeError(w, http.StatusNotFound, "nothing to restore: the undo window has passed or it was never deleted")
		return
	}
	if err != nil {
		rt.internalError(w, "api: restore recently deleted", err, slog.String("name", name))
		return
	}
	if kind == store.RecentlyDeletedApp {
		// A replayed approval has no session: the requester passed this check when parking it.
		if r.Context().Value(riskyApprovedKey{}) == nil && !rt.authorizeAppRestore(w, r, e) {
			return
		}
		var snap store.DesiredService
		if json.Unmarshal([]byte(e.Snapshot), &snap) == nil {
			// Checked on a replayed approval too: the volume may have gone while it waited.
			if missing := rt.missingRestoreVolume(r.Context(), snap); missing != "" {
				writeError(w, http.StatusConflict, fmt.Sprintf("volume %q is gone from its node, so the app cannot be restored with its data; restore the volume from a backup first", missing))
				return
			}
			if rt.holdRiskyAction(w, r, snap.EnvironmentID, name, store.DeployApprovalActionRestoreApp, "") {
				return
			}
		}
		unlock := lockAppName(name)
		// Re-read under the lock so a restore never applies an older snapshot beside newer parked secrets.
		cur, lerr := rt.liveDeleted(r.Context(), kind, name)
		switch {
		case errors.Is(lerr, store.ErrRecentlyDeletedNotFound):
			unlock()
			writeError(w, http.StatusNotFound, "nothing to restore: the undo window has passed or it was never deleted")
			return
		case lerr != nil:
			unlock()
			rt.internalError(w, "api: restore recently deleted", lerr, slog.String("name", name))
			return
		// Access was checked against e, so a newer delete of the name needs a new request.
		case !cur.DeletedAt.Equal(e.DeletedAt):
			unlock()
			writeError(w, http.StatusConflict, "it was deleted again while restoring, check the entry and retry")
			return
		}
		if guard := rt.approvedTargetGuard(r.Context()); guard != nil {
			if gerr := guard(snap); gerr != nil {
				unlock()
				var superseded *deployApprovalDecisionError
				if errors.As(gerr, &superseded) {
					writeError(w, superseded.status, superseded.reason)
					return
				}
				rt.internalError(w, "api: restore recently deleted: check approval", gerr, slog.String("name", name))
				return
			}
		}
		err = rt.restoreDeletedApp(r.Context(), cur, func(mounts []store.ServiceBindMount) (string, error) {
			return rt.restoreMountRefusal(r, mounts)
		})
		if err == nil {
			restoredNeeds = undoCategoriesFromSnapshot(cur.Snapshot)
			rt.closePendingApprovals(r.Context(), store.DeployApprovalActionRestoreApp, name)
			// The entry stays if the parked copy cannot be erased, so the purge erases it later.
			if serr := rt.dropParkedSecrets(r.Context(), name); serr != nil {
				rt.logger.Warn("api: erase parked secrets failed", slog.String("name", name), slog.String("error", serr.Error()))
			} else if derr := st.DeleteRecentlyDeleted(r.Context(), kind, name); derr != nil {
				rt.logger.Warn("api: clear restored undo entry failed", slog.String("name", name), slog.String("error", derr.Error()))
			}
		}
		unlock()
	} else {
		if !rt.authorizeDatabaseRestore(w, r, e) {
			return
		}
		unlock := lockAppName(name)
		// Re-read under the lock so a concurrent restore or purge cannot be restored twice.
		cur, lerr := rt.liveDeleted(r.Context(), kind, name)
		switch {
		case errors.Is(lerr, store.ErrRecentlyDeletedNotFound):
			unlock()
			writeError(w, http.StatusNotFound, "nothing to restore: the undo window has passed or it was never deleted")
			return
		case lerr != nil:
			unlock()
			rt.internalError(w, "api: restore recently deleted", lerr, slog.String("name", name))
			return
		// Access was checked against e, so a newer delete of the name needs a new request.
		case !cur.DeletedAt.Equal(e.DeletedAt):
			unlock()
			writeError(w, http.StatusConflict, "it was deleted again while restoring, check the entry and retry")
			return
		}
		err = rt.restoreDeletedDatabase(r.Context(), cur, rt.databaseCanSee(r))
		if err == nil {
			// The entry stays if the parked copy cannot be erased, so the purge erases it later.
			if serr := rt.dropParkedDatabaseSecrets(r.Context(), name); serr != nil {
				rt.logger.Warn("api: erase parked database credentials failed", slog.String("name", name), slog.String("error", serr.Error()))
			} else if derr := rt.clearRestoredDatabaseEntry(r.Context(), st, cur); derr != nil {
				// Only the row restored from is cleared; a newer delete of the same name stays.
				rt.logger.Warn("api: clear restored undo entry failed", slog.String("name", name), slog.String("error", derr.Error()))
			}
		}
		unlock()
	}
	var forbidden errRestoreForbidden
	if errors.As(err, &forbidden) {
		writeError(w, http.StatusForbidden, forbidden.Error())
		return
	}
	var taken *store.ErrDomainTaken
	if errors.As(err, &taken) {
		writeError(w, http.StatusConflict, rt.domainTakenMessage(r, taken))
		return
	}
	var conflict errRestoreConflict
	if errors.As(err, &conflict) {
		writeError(w, http.StatusConflict, conflict.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: restore recently deleted failed", err, slog.String("name", name))
		return
	}
	if kind == store.RecentlyDeletedDatabase {
		rt.changes.Publish(changeDatabases, name)
	} else {
		rt.changes.Publish(changeApps, name)
	}
	rt.nudgeReconciler()
	if kind == store.RecentlyDeletedApp {
		writeJSON(w, http.StatusOK, map[string]any{"status": "restored", "kind": kind, "name": name, "needs_attention": rt.restoreAttentionItems(name, restoredNeeds)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restored", "kind": kind, "name": name})
}

// AuditActionAppPurge is the audit event for ending an app's undo window early.
const AuditActionAppPurge = "app.purge"

// deletedAppDataPurger is the store surface that erases the history kept for a deleted app.
type deletedAppDataPurger interface {
	PurgeDeletedAppData(ctx context.Context, name string) error
}

// handlePurgeRecentlyDeleted handles DELETE /api/v1/recently-deleted/{kind}/{name}.
// It ends the undo window of one deleted app now, erasing its parked secrets and kept history so the name is free.
// A failed DNS cleanup is reported as dns_failed, not retried.
func (rt *Router) handlePurgeRecentlyDeleted(w http.ResponseWriter, r *http.Request) {
	kind, name := r.PathValue("kind"), r.PathValue("name")
	const gone = "nothing to purge: the undo window has passed or it was never deleted"
	st := rt.recentlyDeleted()
	if st == nil {
		writeError(w, http.StatusNotFound, gone)
		return
	}
	if kind != store.RecentlyDeletedApp {
		writeError(w, http.StatusBadRequest, "purge supports deleted apps only")
		return
	}
	body, ok := decodeJSON[restoreConfirmBody](w, r, 4096, decodeMessage("purge needs confirm set to the exact app name"))
	if !ok {
		return
	}
	unlock := lockAppName(name)
	defer unlock()
	e, err := rt.liveDeleted(r.Context(), kind, name)
	if errors.Is(err, store.ErrRecentlyDeletedNotFound) || (err == nil && !rt.deletedVisibleToCaller(r, e)) {
		writeError(w, http.StatusNotFound, gone)
		return
	}
	if err != nil {
		rt.internalError(w, "api: purge recently deleted", err, slog.String("name", name))
		return
	}
	if body.Confirm != e.Name {
		writeError(w, http.StatusBadRequest, "purge needs confirm set to the exact app name")
		return
	}
	if !rt.authorizeAppPurge(w, r, e) {
		return
	}
	appGone := rt.appGone(r.Context(), name)
	// One transaction drops the undo entry, kept history and parked secrets, so a failure never leaves a
	// restorable entry without its secrets.
	if p, ok := rt.apps.(deletedAppDataPurger); ok {
		if err := p.PurgeDeletedAppData(r.Context(), name); err != nil {
			rt.internalError(w, "api: purge erase kept data", err, slog.String("name", name))
			return
		}
	} else {
		if err := rt.dropParkedSecrets(r.Context(), name); err != nil {
			rt.internalError(w, "api: purge erase parked secrets", err, slog.String("name", name))
			return
		}
		if err := st.DeleteRecentlyDeleted(r.Context(), kind, name); err != nil {
			rt.internalError(w, "api: purge drop undo entry", err, slog.String("name", name))
			return
		}
	}
	if appGone {
		rt.forgetAppMutes(r.Context(), time.Now(), name)
		rt.forgetDeployChecks(name)
	}
	rt.dropDeletedAppSourceMaps(r.Context(), name, e.DeletedAt)
	rt.removeExpiredAppImages(context.WithoutCancel(r.Context()), e)
	rt.removePurgedAppNetwork(r.Context(), e.Snapshot)
	kept := keptVolumeNames(e.Snapshot, name)
	failed := rt.removeExpiredAppDNS(r.Context(), []store.RecentlyDeleted{e})
	if len(failed) > 0 {
		rt.logger.Warn("api: purge: dns removal failed", slog.String("name", name), slog.Any("domains", failed))
	}
	rt.auditAppPurge(r, name)
	rt.changes.Publish(changeApps, name)
	resp := map[string]any{"status": "purged", "kind": kind, "name": name}
	if len(failed) > 0 {
		resp["dns_failed"] = failed
	}
	if len(kept) > 0 {
		resp["kept_volumes"] = kept
		resp["message"] = "named data volumes were left in place; remove each with: docker volume rm <name>"
	}
	writeJSON(w, http.StatusOK, resp)
}

// keptVolumeNames lists the named data volumes of a purged app. Purge never deletes volumes, and the
// per-app image cache volume is removed on delete, so it is not listed.
func keptVolumeNames(snapshot, app string) []string {
	var svc store.DesiredService
	if json.Unmarshal([]byte(snapshot), &svc) != nil {
		return nil
	}
	var out []string
	for _, v := range svc.Volumes {
		if v.Name == "" || v.Name == deploy.NextImageCacheVolume(app) {
			continue
		}
		out = append(out, v.Name)
	}
	return out
}

func (rt *Router) auditAppPurge(r *http.Request, app string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: app purge audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: http.MethodDelete, Path: "/api/v1/recently-deleted/app/" + app, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionAppPurge, Detail: "{}",
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: app purge audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}

type errRestoreConflict string

func (e errRestoreConflict) Error() string { return string(e) }

type errRestoreForbidden string

func (e errRestoreForbidden) Error() string { return string(e) }

// undecidedRestoreStore brings an app back stopped while the files of a cut off restore may be incomplete.
type undecidedRestoreStore interface {
	HasUndecidedRestore(ctx context.Context, name string) (bool, error)
	KeepUndecidedRestores(ctx context.Context, name string) error
	// The insert decides whether the app starts, so a store without it cannot hold one back.
	InsertSuspendedDesiredService(ctx context.Context, svc store.DesiredService) error
}

// restoreDeletedApp brings e back. mountRefusal is asked when its host mounts would join shared keys that run code.
func (rt *Router) restoreDeletedApp(ctx context.Context, e store.RecentlyDeleted, mountRefusal func([]store.ServiceBindMount) (string, error)) (err error) {
	if store.IsCanaryService(e.Name) {
		return errRestoreConflict(msgNameUnavailable)
	}
	if _, err := rt.apps.GetDesiredService(ctx, e.Name); err == nil {
		return errRestoreConflict("an app named " + e.Name + " exists again; rename or delete it first")
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return err
	}
	if other, err := rt.nameTakenByOtherKind(ctx, e.Name, store.NameKindApp, false); err != nil {
		return err
	} else if other {
		return errRestoreConflict(msgNameUnavailable)
	}
	snap, err := readAppUndo(e.Snapshot)
	if err != nil {
		return err
	}
	svc := snap.DesiredService
	if err := rt.fitRestoreTargets(ctx, svc.NodeID, &svc.ProjectID, &svc.EnvironmentID); err != nil {
		return err
	}
	delete(svc.Labels, undoRemoveDNSLabel)
	if len(snap.Undo.Needs) > 0 {
		if svc.Labels == nil {
			svc.Labels = map[string]string{}
		}
		svc.Labels[undoNeedsLabel] = strings.Join(snap.Undo.Needs, ".")
	}
	if st, msg := rt.enforceServiceImageSignature(ctx, svc); st != 0 {
		return errRestoreConflict(msg)
	}
	node, project := svc.NodeID, svc.ProjectID
	svc.AppID = ""
	// Insert first: on a lost race the name belongs to another app and its secrets must stay untouched.
	held := false
	holds, _ := rt.apps.(undecidedRestoreStore)
	if holds != nil {
		if held, err = holds.HasUndecidedRestore(ctx, e.Name); err != nil {
			return err
		}
	}
	if len(svc.BindMounts) > 0 {
		// Held to the end: shared env writes see the app only once its project and environment are set.
		defer lockRunKeys()()
		holds, err := rt.restoreJoinsRunKeys(ctx, svc)
		if err != nil {
			return err
		}
		if holds {
			if msg, err := mountRefusal(svc.BindMounts); err != nil {
				return err
			} else if msg != "" {
				return errRestoreForbidden(msg)
			}
		}
	}
	if err := insertedSaver(rt.apps, held, rt.apps.SaveDesiredService)(rt.undoNameContext(ctx, store.NameKindApp, e.Name), svc); err != nil {
		if errors.Is(err, store.ErrServiceExists) {
			return errRestoreConflict("an app named " + e.Name + " exists again; rename or delete it first")
		}
		return err
	}
	// A half-restored app would block the retry, so a failure puts it back to deleted; the parked secrets stay.
	defer func() {
		if err == nil {
			return
		}
		bg := context.WithoutCancel(ctx)
		if derr := rt.apps.DeleteDesiredService(store.WithKeptRevisions(bg), e.Name); derr != nil {
			// The app stays live, so its secrets must stay too.
			rt.logger.Warn("api: roll back failed app restore", slog.String("name", e.Name), slog.String("error", derr.Error()))
			return
		}
		if rt.secrets != nil && secrets.AppNamespace(e.Name) == nil {
			_ = rt.secrets.DeleteAll(bg, e.Name)
		}
	}()
	if held {
		if err := holds.KeepUndecidedRestores(ctx, e.Name); err != nil {
			return err
		}
	}
	if err := rt.saveCarriedEnvSettings(ctx, e.Name, snap.Undo.EnvSettings); err != nil {
		return err
	}
	if err := rt.restoreParkedSecrets(ctx, e.Name); err != nil {
		return err
	}
	if project != "" {
		if err := rt.apps.UpdateServiceProject(ctx, e.Name, project); err != nil {
			return err
		}
	}
	if node != "" {
		if err := rt.apps.UpdateServiceNode(ctx, e.Name, node); err != nil {
			return err
		}
	}
	// The restored app is a new life of the name; the kept webhook follows it.
	if rt.functionTriggers != nil {
		if _, err := rt.functionTriggers.GetFunctionWebhook(ctx, e.Name); err == nil {
			if err := rt.bindFunctionWebhook(ctx, e.Name); err != nil {
				return err
			}
		}
	}
	if svc.EnvironmentID != "" {
		if es, ok := rt.apps.(interface {
			SetServiceEnvironment(ctx context.Context, serviceName, envID string) error
		}); ok {
			if err := es.SetServiceEnvironment(ctx, e.Name, svc.EnvironmentID); err != nil {
				return err
			}
		}
	}
	// Comes back stopped so nothing runs until the owner starts it.
	if err := rt.apps.UpdateServiceSuspended(ctx, e.Name, true); err != nil {
		return err
	}
	// Last fallible step: a rolled back restore must leave the hooks on the deleted life for the retry.
	if err := rt.bindWebhookInbox(ctx, e.Name, snap.Incarnation); err != nil {
		return err
	}
	rt.restoreAppFirewallRules(ctx, e.Name, snap.Undo.FirewallRules)
	rt.restoreAppFunctionRoutes(ctx, e.Name, snap.Undo.FunctionRoutes)
	rt.restoreAppSleep(ctx, e.Name, snap.Undo.Sleep)
	return nil
}

// clearRestoredDatabaseEntry drops the undo row only while it is still the one restored from.
func (rt *Router) clearRestoredDatabaseEntry(ctx context.Context, st recentlyDeletedStore, e store.RecentlyDeleted) error {
	cur, err := st.GetRecentlyDeleted(ctx, e.Kind, e.Name)
	if errors.Is(err, store.ErrRecentlyDeletedNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !cur.DeletedAt.Equal(e.DeletedAt) {
		return nil
	}
	return st.DeleteRecentlyDeleted(ctx, e.Kind, e.Name)
}

func (rt *Router) restoreDeletedDatabase(ctx context.Context, e store.RecentlyDeleted, canSee func(string) bool) (err error) {
	if secrets.AppNamespace(e.Name) != nil {
		return errRestoreConflict(reservedAppNameMessage)
	}
	var d store.DesiredDatabase
	if err := json.Unmarshal([]byte(e.Snapshot), &d); err != nil {
		return err
	}
	d.ExistingVolume = "reuse"
	var extra databaseUndoSnapshot
	if err := json.Unmarshal([]byte(e.Snapshot), &extra); err != nil {
		return err
	}
	envID := extra.EnvironmentID
	if err := rt.fitRestoreTargets(ctx, d.NodeID, &d.ProjectID, &envID); err != nil {
		return err
	}
	if other, err := rt.nameTakenByOtherKind(ctx, e.Name, store.NameKindDatabase, false); err != nil {
		return err
	} else if other {
		return errRestoreConflict(msgNameUnavailable)
	}
	if _, gerr := rt.databases.GetDesiredDatabase(ctx, e.Name); gerr == nil {
		return errRestoreConflict(visibleOrGeneric(canSee, "a database named "+e.Name+" exists again; rename or delete it first", e.Name))
	}
	if err := rt.restoreParkedDatabaseSecrets(ctx, e.Name); err != nil {
		return err
	}
	if err := rt.insertDesiredDatabase(rt.undoNameContext(ctx, store.NameKindDatabase, e.Name), d); err != nil {
		if errors.Is(err, store.ErrDatabaseExists) {
			return errRestoreConflict(visibleOrGeneric(canSee, "a database named "+e.Name+" exists again; rename or delete it first", e.Name))
		}
		rt.eraseRestoredDatabaseSecrets(ctx, e.Name)
		return err
	}
	parker, canPark := rt.recentlyDeleted().(databaseSettingsParker)
	// A half-restored row would block the retry with a conflict, so undo the insert on failure.
	defer func() {
		if err != nil {
			if canPark {
				if perr := parker.DropDatabaseNameSettings(context.WithoutCancel(ctx), e.Name, e.Snapshot); perr != nil {
					rt.logger.Warn("api: roll back restored database settings", slog.String("name", e.Name), slog.String("error", perr.Error()))
				}
			}
			rt.eraseRestoredDatabaseSecrets(ctx, e.Name)
			if derr := rt.databases.DeleteDesiredDatabase(context.WithoutCancel(ctx), e.Name); derr != nil {
				rt.logger.Warn("api: roll back failed database restore", slog.String("name", e.Name), slog.String("error", derr.Error()))
			}
		}
	}()
	if canPark {
		// The insert moves rows of an entry with nothing parked into it, so read the entry again.
		cur, gerr := rt.recentlyDeleted().GetRecentlyDeleted(ctx, e.Kind, e.Name)
		if gerr != nil && !errors.Is(gerr, store.ErrRecentlyDeletedNotFound) {
			return gerr
		}
		if gerr == nil {
			e.Snapshot = cur.Snapshot
		}
		if err := parker.RestoreDatabaseNameSettings(ctx, e.Name, e.Snapshot); err != nil {
			return err
		}
	}
	if d.NodeID != "" {
		if err := rt.databases.UpdateDatabaseNode(ctx, e.Name, d.NodeID); err != nil {
			return err
		}
	}
	if d.ProjectID != "" {
		if err := rt.databases.UpdateDatabaseProject(ctx, e.Name, d.ProjectID); err != nil {
			return err
		}
	}
	if err := rt.dropMissingBackupTargets(ctx, &d); err != nil {
		return err
	}
	if d.BackupTargetID != "" || d.BackupSchedule != "" {
		if err := rt.databases.SetDatabaseBackupSchedule(ctx, e.Name, d.BackupTargetID, d.BackupSchedule, d.BackupRetain, d.BackupRetainDays); err != nil {
			return err
		}
		if err := rt.setDatabaseBackupTimezone(ctx, e.Name, d.BackupTimezone); err != nil {
			return err
		}
	}
	if envID != "" {
		if err := rt.setDatabaseEnvironment(ctx, e.Name, envID); err != nil {
			return err
		}
	}
	return rt.restoreDatabaseSchedules(ctx, d)
}

// databaseUndoSnapshot adds what the database record does not carry to its undo entry.
type databaseUndoSnapshot struct {
	store.DesiredDatabase
	EnvironmentID string `json:"undo_environment_id,omitempty"`
}

// databaseSnapshot fails when the environment cannot be read, so a restore never drops its protection.
func (rt *Router) databaseSnapshot(ctx context.Context, d store.DesiredDatabase) (databaseUndoSnapshot, error) {
	snap := databaseUndoSnapshot{DesiredDatabase: d}
	if rt.environments == nil {
		return snap, nil
	}
	ref, err := rt.environments.EnvironmentOfDatabase(ctx, d.Name)
	if err != nil {
		return snap, err
	}
	if ref != nil {
		snap.EnvironmentID = ref.ID
	}
	return snap, nil
}

// dropMissingBackupTargets clears references to targets deleted during the undo window.
// A dump schedule without its target goes too; it could never run.
func (rt *Router) dropMissingBackupTargets(ctx context.Context, d *store.DesiredDatabase) error {
	if rt.backupTargets == nil {
		return nil
	}
	missing := func(id string) (bool, error) {
		if id == "" {
			return false, nil
		}
		_, err := rt.backupTargets.GetBackupTarget(ctx, id)
		if errors.Is(err, store.ErrBackupTargetNotFound) {
			return true, nil
		}
		return false, err
	}
	gone, err := missing(d.BackupTargetID)
	if err != nil {
		return err
	}
	if gone {
		d.BackupTargetID, d.BackupSchedule = "", ""
	}
	if gone, err = missing(d.BaseBackupTargetID); err != nil {
		return err
	} else if gone {
		d.BaseBackupTargetID = ""
	}
	if gone, err = missing(d.OplogTargetID); err != nil {
		return err
	} else if gone {
		d.OplogTargetID = ""
	}
	return nil
}

// databaseScheduleRestorer holds the settings the insert does not write.
type databaseScheduleRestorer interface {
	SetDatabaseBackupPaused(ctx context.Context, name string, paused bool) error
	SetDatabasePITR(ctx context.Context, name string, enabled bool, enabledAt string) error
	SetDatabaseBaseBackupSchedule(ctx context.Context, name, schedule, targetID string) error
	SetDatabaseOplogCapture(ctx context.Context, name, targetID, enabledAt string, retentionDays int) error
	SetDatabasePooler(ctx context.Context, name string, enabled bool) error
	SetDatabasePoolerTuning(ctx context.Context, name string, poolSize, maxClientConn int) error
}

func (rt *Router) restoreDatabaseSchedules(ctx context.Context, d store.DesiredDatabase) error {
	st, ok := rt.databases.(databaseScheduleRestorer)
	if !ok {
		return nil
	}
	// Log coverage starts again now: nothing was shipped while the database was deleted.
	now := time.Now().UTC().Format(time.RFC3339)
	if d.BackupPaused {
		if err := st.SetDatabaseBackupPaused(ctx, d.Name, true); err != nil {
			return err
		}
	}
	if d.PITREnabled {
		if err := st.SetDatabasePITR(ctx, d.Name, true, now); err != nil {
			return err
		}
	}
	if d.BaseBackupSchedule != "" || d.BaseBackupTargetID != "" {
		if err := st.SetDatabaseBaseBackupSchedule(ctx, d.Name, d.BaseBackupSchedule, d.BaseBackupTargetID); err != nil {
			return err
		}
	}
	if d.OplogTargetID != "" {
		if err := st.SetDatabaseOplogCapture(ctx, d.Name, d.OplogTargetID, now, d.OplogRetentionDays); err != nil {
			return err
		}
	}
	if d.PoolerPoolSize != 0 || d.PoolerMaxClientConn != 0 {
		if err := st.SetDatabasePoolerTuning(ctx, d.Name, d.PoolerPoolSize, d.PoolerMaxClientConn); err != nil {
			return err
		}
	}
	if d.PoolerEnabled {
		return st.SetDatabasePooler(ctx, d.Name, true)
	}
	return nil
}

// fitRestoreTargets refuses a restore onto a removed server, and clears a project or environment
// deleted since, as deleting it does for a live resource.
func (rt *Router) fitRestoreTargets(ctx context.Context, nodeID string, projectID, envID *string) error {
	if nodeID != "" && rt.nodes != nil {
		if _, err := rt.nodes.GetNode(ctx, nodeID); errors.Is(err, store.ErrNodeNotFound) {
			return errRestoreConflict("the server it ran on has been removed, so it cannot be restored there")
		} else if err != nil {
			return err
		}
	}
	if *projectID != "" && rt.projects != nil {
		if _, err := rt.projects.GetProject(ctx, *projectID); errors.Is(err, store.ErrProjectNotFound) {
			*projectID = ""
		} else if err != nil {
			return err
		}
	}
	if *envID != "" {
		ref, err := rt.deletedAppEnvironment(ctx, store.DesiredService{EnvironmentID: *envID})
		if err != nil {
			return err
		}
		if ref == nil {
			*envID = ""
		}
	}
	return nil
}

// SweepRecentlyDeleted drops entries older than the undo window. At 0 days the window is off and
// anything left is dropped too.
func (rt *Router) SweepRecentlyDeleted(ctx context.Context, now time.Time) (int, error) {
	st := rt.recentlyDeleted()
	if st == nil {
		return 0, nil
	}
	cutoff := now.Add(-rt.recentlyDeletedWindow(ctx))
	// Hold each expiring app's name lock so a restore that already re-read its entry finishes first.
	var expired []store.RecentlyDeleted
	all, err := st.ListRecentlyDeleted(ctx)
	if err != nil {
		return 0, fmt.Errorf("api: list recently deleted before purge: %w", err)
	}
	var names, dbNames []string
	for _, e := range all {
		if e.Kind == store.RecentlyDeletedApp && e.DeletedAt.Before(cutoff) {
			names = append(names, e.Name)
			expired = append(expired, e)
		}
		if e.Kind == store.RecentlyDeletedDatabase && e.DeletedAt.Before(cutoff) {
			dbNames = append(dbNames, "database:"+e.Name)
		}
	}
	names = append(names, dbNames...)
	sort.Strings(names)
	for _, n := range names {
		defer lockAppName(n)()
	}
	began := time.Now()
	gone := rt.expiredDeletedApps(ctx, st, cutoff)
	n, err := st.PurgeRecentlyDeleted(ctx, cutoff)
	if err == nil {
		rt.forgetAppMutes(ctx, began, gone...)
		rt.forgetDeployChecks(gone...)
		rt.removeExpiredAppDNS(ctx, expired)
		for _, e := range expired {
			rt.dropDeletedAppSourceMaps(ctx, e.Name, e.DeletedAt)
			rt.removeExpiredAppImages(ctx, e)
			rt.removePurgedAppNetwork(ctx, e.Snapshot)
		}
	}
	return n, err
}

// removeExpiredAppDNS drops the platform's records for an app whose delete opted in
// once its undo window ended, skipping any name another app has claimed since.
func (rt *Router) removeExpiredAppDNS(ctx context.Context, expired []store.RecentlyDeleted) (failed []string) {
	owners, _ := rt.apps.(interface {
		DomainOwnerOf(ctx context.Context, domain string) (string, bool, error)
	})
	for _, e := range expired {
		snap, err := readAppUndo(e.Snapshot)
		labelOnly := err == nil && snap.dnsChoiceOnlyInLabel(e.Snapshot)
		if err != nil || (!snap.Undo.RemoveDNS && !labelOnly) {
			continue
		}
		free := make([]string, 0, len(snap.Domains))
		for _, d := range snap.Domains {
			if owners != nil {
				if _, found, err := owners.DomainOwnerOf(ctx, d); err != nil || found {
					continue
				}
			}
			free = append(free, d)
		}
		if labelOnly {
			if len(free) > 0 {
				rt.logger.Warn("api: dns records of a deleted app were kept, its undo entry is from an older version; remove them by hand if unused",
					slog.String("name", e.Name), slog.Any("domains", free))
			}
			continue
		}
		for _, res := range rt.removeDeletedAppDNS(ctx, e.Name, free) {
			if res.State == removalStateUnclear && !slices.Contains(failed, res.Name) {
				failed = append(failed, res.Name)
			}
		}
	}
	return failed
}

// StartRecentlyDeletedSweeper runs SweepRecentlyDeleted hourly until ctx ends.
func (rt *Router) StartRecentlyDeletedSweeper(ctx context.Context) {
	footprint.Schedule(ctx, "recently deleted purge", recentlyDeletedSweepEvery, rt.logger, func(ctx context.Context) error {
		_, err := rt.SweepRecentlyDeleted(ctx, time.Now())
		return err
	})
}
