package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/offlinedrive"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// offlineDriveHistoryRows bounds how far back one pass looks for missing backups.
const offlineDriveHistoryRows = 2000

// startOfflineDrive copies new backups to the removable drive once a folder is configured.
func startOfflineDrive(ctx context.Context, logger *slog.Logger, dataDir string, db *store.DB, fetch *backup.DownloadRunner,
	settings *runtimesettings.Service, notify func(context.Context, string) error) {
	syncer := &offlinedrive.Syncer{
		Settings: func(c context.Context) offlinedrive.Settings {
			v := settings.OfflineDrive(c)
			return offlinedrive.Settings{Path: v.Path, MaxAge: v.MaxAge, MinFreeBytes: int64(v.MinFreeMB) << 20,
				UnseenAfter: v.UnseenAfter, NotifyInterval: v.NotifyInterval, DriveIDs: v.DriveIDs, AllowUnencrypted: v.AllowUnencrypted,
				RetryBackoff: v.RetryBackoff, RetryBackoffMax: v.RetryBackoffMax, FailureNotice: v.FailureNotice}
		},
		Backups: func(c context.Context) ([]offlinedrive.Item, error) {
			rows, err := db.ListAllBackupHistory(c, offlineDriveHistoryRows, nil)
			if err != nil {
				return nil, err
			}
			return offlineDriveItems(rows), nil
		},
		Fetch:     fetch.Download,
		Notify:    notify,
		StateFile: filepath.Join(dataDir, "offline-drive.json"),
		Avoid:     []string{dataDir},
		Logger:    logger,
	}
	configured := func(c context.Context) bool { return settings.OfflineDrive(c).Path != "" }
	startWhenConfigured(ctx, time.Minute, configured, func() {
		go runOfflineDrive(ctx, logger, syncer, settings)
	})
}

func runOfflineDrive(ctx context.Context, logger *slog.Logger, syncer *offlinedrive.Syncer, settings *runtimesettings.Service) {
	// ref: 4adb3e4ceb62
	if dir := settings.OfflineDrive(ctx).Path; offlinedrive.InContainer() {
		if _, err := os.Stat(dir); err != nil {
			logger.Warn("offline drive: folder is not visible in this container", slog.String("path", dir), slog.String("fix", offlinedrive.ContainerHint(dir)))
		}
	}
	last := ""
	for {
		msg := ""
		if _, err := syncer.RunOnce(ctx); err != nil && ctx.Err() == nil {
			msg = err.Error()
		}
		// A lasting fault is logged once, not on every pass.
		if msg != "" && msg != last {
			logger.Warn("offline drive pass failed", slog.String("error", msg))
		}
		last = msg
		select {
		case <-ctx.Done():
			return
		case <-offlinedrive.PassRequested():
		case <-time.After(max(settings.OfflineDrive(ctx).Interval, time.Second)):
		}
	}
}

// offlineDriveItems keeps finished backups stored as one object. Incremental
// snapshots are left out: reading one gives plain files, not the sealed bytes.
func offlineDriveItems(rows []store.BackupHistory) []offlinedrive.Item {
	var out []offlinedrive.Item
	for _, h := range rows {
		if h.Status != store.BackupStatusSucceeded || h.ObjectKey == "" || backup.IsResticKey(h.ObjectKey) {
			continue
		}
		at, err := time.Parse(time.RFC3339, h.FinishedAt)
		if err != nil {
			continue
		}
		name := h.DatabaseName
		if h.ResourceKind == store.BackupResourceKindVolume {
			name = h.ServiceName + "/" + h.VolumeName
		}
		out = append(out, offlinedrive.Item{Finished: at, Manifest: offlinedrive.Manifest{
			HistoryID: h.ID, Resource: name, ResourceKind: h.ResourceKind, ObjectKey: h.ObjectKey, SizeBytes: h.SizeBytes,
			ChecksumSHA256: h.ChecksumSHA256, Codec: h.Codec, ManifestDigest: h.ManifestDigest,
			ManifestFiles: h.ManifestFiles, ManifestBytes: h.ManifestBytes, FinishedAt: h.FinishedAt,
		}})
	}
	return out
}
