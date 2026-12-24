package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	backupStateYes     = "yes"
	backupStateNo      = "no"
	backupStateNoData  = "no_data"
	backupStateUnknown = "unknown"

	// updateBackupLookback is how many recent runs are searched for a successful one.
	updateBackupLookback = 10
)

type updateBackup struct {
	State string     `json:"state"`
	At    *time.Time `json:"at,omitempty"`
}

func restorePointBackup(u updateUndo) updateBackup {
	switch u.Kind {
	case undoRestorePoint:
		return updateBackup{State: backupStateYes}
	case undoNone:
		return updateBackup{State: backupStateNo}
	}
	return updateBackup{State: backupStateUnknown}
}

func latestSuccess(hist []store.BackupHistory) *time.Time {
	var latest *time.Time
	for _, h := range hist {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		if t, err := time.Parse(time.RFC3339, h.FinishedAt); err == nil && (latest == nil || t.After(*latest)) {
			latest = &t
		}
	}
	return latest
}

func (rt *Router) databaseBackupState(ctx context.Context, name string) updateBackup {
	if rt.backupHistory == nil {
		return updateBackup{State: backupStateUnknown}
	}
	hist, err := rt.backupHistory.ListBackupHistory(ctx, name, updateBackupLookback, nil)
	if err != nil {
		rt.logger.Warn("api: update center: read backup history", slog.String("database", name), slog.String("error", err.Error()))
		return updateBackup{State: backupStateUnknown}
	}
	if at := latestSuccess(hist); at != nil {
		return updateBackup{State: backupStateYes, At: at}
	}
	return updateBackup{State: backupStateNo}
}

func (rt *Router) appBackupState(ctx context.Context, appID string) updateBackup {
	services, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		rt.logger.Warn("api: update center: list app services", slog.String("app", appID), slog.String("error", err.Error()))
		return updateBackup{State: backupStateUnknown}
	}
	return rt.volumeBackupState(ctx, services)
}

// volumeBackupState is yes only when every owned volume has a copy; At is the oldest of those newest copies.
func (rt *Router) volumeBackupState(ctx context.Context, services []store.DesiredService) updateBackup {
	var oldest *time.Time
	for _, svc := range services {
		for _, v := range svc.Volumes {
			logical, owned := ownedVolume(svc, v)
			if !owned {
				continue
			}
			if rt.serviceVolumeBackupHistory == nil {
				return updateBackup{State: backupStateUnknown}
			}
			hist, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, svc.Name, logical, updateBackupLookback, nil)
			if err != nil {
				rt.logger.Warn("api: update center: read volume backup history", slog.String("app", svc.Name), slog.String("error", err.Error()))
				return updateBackup{State: backupStateUnknown}
			}
			at := latestSuccess(hist)
			if at == nil {
				return updateBackup{State: backupStateNo}
			}
			if oldest == nil || at.Before(*oldest) {
				oldest = at
			}
		}
	}
	if oldest == nil {
		return updateBackup{State: backupStateNoData}
	}
	return updateBackup{State: backupStateYes, At: oldest}
}
