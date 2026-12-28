package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// snapshotEngineVolume marks a pre-update row that holds a volume, not a database.
const snapshotEngineVolume = "volume"

// snapshotVolumes backs up every named volume of svcs and records one row each under app.
func (rt *Router) snapshotVolumes(ctx context.Context, app, prior, targetID string, targetErr error, svcs []store.DesiredService) []store.PredeploySnapshot {
	// ref: ab3aae3b7118
	var rows []store.PredeploySnapshot
	for _, svc := range svcs {
		for _, v := range svc.Volumes {
			logical, owned := ownedVolume(svc, v)
			if !owned {
				continue
			}
			row := store.PredeploySnapshot{
				App: app, PriorDeployID: prior, DatabaseName: svc.Name + "/" + logical, Engine: snapshotEngineVolume,
				Status: store.PredeploySnapshotFailed, CreatedAt: time.Now().UTC().Format(time.RFC3339),
			}
			id, err := randomPredeploySnapshotID()
			if err != nil {
				rt.logger.Error("api: volume snapshot id failed", slog.String("error", err.Error()))
				row.Error = err.Error()
				rows = append(rows, row)
				continue
			}
			row.ID = id
			if targetErr != nil {
				row.Error = targetErr.Error()
			} else if historyID, size, err := rt.backupVolumeNow(ctx, svc, logical, targetID); err != nil {
				row.BackupHistoryID, row.Error = historyID, err.Error()
			} else {
				row.BackupHistoryID, row.SizeBytes, row.Status = historyID, size, store.PredeploySnapshotSucceeded
			}
			if err := rt.predeploySnapshots.SavePredeploySnapshot(ctx, row); err != nil {
				rt.logger.Error("api: record volume snapshot failed", slog.String("id", row.ID), slog.String("error", err.Error()))
				// Nothing could find this backup again, so it does not count as one.
				rt.deleteSnapshotBackup(context.WithoutCancel(ctx), row.BackupHistoryID)
				row.ID, row.BackupHistoryID, row.SizeBytes = "", "", 0
				row.Status, row.Error = store.PredeploySnapshotFailed, "the snapshot could not be recorded"
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// ownedVolume is the logical name backups are filed under (v.Name is the Docker name).
// A shared volume belongs to the service that created it, so it is covered once.
func ownedVolume(svc store.DesiredService, v store.ServiceVolume) (string, bool) {
	if v.Owner != "" && v.Owner != svc.Name {
		return "", false
	}
	return strings.TrimPrefix(v.Name, store.ServiceVolumeName(svc.Name, "")), true
}

func (rt *Router) backupVolumeNow(ctx context.Context, svc store.DesiredService, volume, targetID string) (string, int64, error) {
	docker, ok := store.ServiceVolumeDockerName(svc, volume)
	if !ok {
		return "", 0, errors.New("volume not found on this app")
	}
	cfg, err := rt.serviceVolumeBackupSchedule.GetServiceVolumeBackupSchedule(ctx, svc.Name, volume)
	if err != nil && !errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
		return "", 0, err
	}
	historyID, err := randomBackupHistoryID()
	if err != nil {
		return "", 0, err
	}
	// A rollback puts this snapshot back over the live volume, so it must hold everything.
	runCtx, cancel := context.WithTimeout(backup.WithoutUserExcludes(ctx), predeploySnapshotTimeout())
	defer cancel()
	if err := rt.serviceVolumeBackupRunner.RunVolumeBackup(runCtx, historyID, svc.Name, volume, docker, targetID, cfg.SqlitePath); err != nil {
		return historyID, 0, err
	}
	h, err := rt.backupHistory.GetBackupHistory(ctx, historyID)
	if err != nil || h.Status != store.BackupStatusSucceeded {
		return historyID, 0, errors.New("backup did not succeed")
	}
	return historyID, h.SizeBytes, nil
}

// failedSnapshots joins the failures of rows, empty when all succeeded.
func failedSnapshots(rows []store.PredeploySnapshot) string {
	var out []string
	for _, p := range rows {
		if p.Status != store.PredeploySnapshotSucceeded {
			out = append(out, p.DatabaseName+": "+p.Error)
		}
	}
	return strings.Join(out, "; ")
}

// updateSnapshotTarget is the app's chosen backup target, or the only one there is.
func (rt *Router) updateSnapshotTarget(ctx context.Context, app string) (string, error) {
	settings, err := rt.predeploySnapshots.GetPredeploySnapshotSettings(ctx, app)
	if err != nil {
		return "", err
	}
	return rt.snapshotTargetID(ctx, settings.TargetID)
}

// snapshotBeforeUpgrade takes the volume snapshots of a stack ahead of a template upgrade.
// With nowhere to put them it returns nil rows and the reason.
func (rt *Router) snapshotBeforeUpgrade(ctx context.Context, appID string) ([]store.PredeploySnapshot, error) {
	if rt.predeploySnapshots == nil || rt.serviceVolumeBackupRunner == nil {
		return nil, errors.New("backups are not configured on this control plane")
	}
	svcs, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	targetID, err := rt.updateSnapshotTarget(ctx, appID)
	if err != nil {
		return nil, err
	}
	rows := rt.snapshotVolumes(ctx, appID, "", targetID, nil, svcs)
	rt.prunePredeploySnapshots(ctx, appID)
	return rows, nil
}

// restoreUpgradeSnapshots puts the volumes back as they were before the upgrade.
func (rt *Router) restoreUpgradeSnapshots(ctx context.Context, appID string, rows []store.PredeploySnapshot) error {
	// Not cancelable: it undoes a failed upgrade, so stopping it would leave new code on old data.
	runCtx := backup.WithoutRunCancel(backup.WithAppStopper(rt.volumeRestoreContext(ctx), rt.stopAppForRestore))
	var errs []error
	for _, p := range rows {
		service, volume, _ := strings.Cut(p.DatabaseName, "/")
		svc, err := rt.apps.GetDesiredService(runCtx, service)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		docker, ok := store.ServiceVolumeDockerName(*svc, volume)
		historyID, idErr := randomRestoreHistoryID()
		if !ok || idErr != nil {
			errs = append(errs, errors.New(p.DatabaseName+": volume cannot be restored"))
			continue
		}
		if other, err := rt.otherVolumeMounter(runCtx, service, docker); err != nil {
			errs = append(errs, err)
			continue
		} else if other != "" {
			errs = append(errs, errors.New(sharedVolumeRestoreMessage(docker)))
			continue
		}
		if err := rt.serviceVolumeRestoreRunner.RunVolumeRestore(runCtx, historyID, service, volume, docker, p.BackupHistoryID); err != nil {
			rt.logger.Error("api: upgrade data restore failed", slog.String("app", appID), slog.String("volume", p.DatabaseName), slog.String("error", err.Error()))
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// takeUpgradeSnapshot snapshots before an upgrade and reports ok=false, after answering, when the
// upgrade must not start: no usable backup, or restore_data without a complete snapshot.
func (rt *Router) takeUpgradeSnapshot(w http.ResponseWriter, r *http.Request, appID string, cfg templateUpgradeSettings, restoreData bool) ([]store.PredeploySnapshot, bool) {
	rows, snapErr := rt.snapshotBeforeUpgrade(r.Context(), appID)
	reason := failedSnapshots(rows)
	if snapErr != nil {
		reason = snapErr.Error()
	}
	refuse := func(msg string, volumes []string) ([]store.PredeploySnapshot, bool) {
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: msg, Code: codeUpgradeBackup, Volumes: volumes})
		return nil, false
	}
	if restoreData && reason != "" {
		return refuse("restore_data needs a snapshot of every volume: "+reason, nil)
	}
	if !cfg.backupRequired {
		return rows, true
	}
	stale, err := rt.volumesWithoutFreshBackup(r.Context(), appID, cfg.backupMaxAge)
	if err != nil {
		rt.internalError(w, "api: template upgrade: check backups failed", err, slog.String("app", appID))
		return nil, false
	}
	if len(stale) > 0 {
		msg := "take a backup of the app volumes first"
		if reason != "" {
			msg += ", the automatic snapshot failed: " + reason
		}
		return refuse(msg, stale)
	}
	return rows, true
}
