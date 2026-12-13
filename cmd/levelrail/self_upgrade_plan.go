package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
)

// dirFreeBytes is the space an unprivileged writer can still use in dir.
func dirFreeBytes(dir string) (int64, error) {
	info, err := diskfree.Stat(dir)
	return info.Free, err
}

// hostDiskReport measures the data dir against what an upgrade keeps on disk.
func hostDiskReport(dataDir, live, exe string) selfupgrade.DiskReport {
	info, err := diskfree.Stat(dataDir)
	return selfupgrade.PlanDisk(info.Free, err, fileSize(live), fileSize(exe), os.Getenv("APP_UPGRADE_MIN_FREE_BYTES"))
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// restoreCommandFor is the host command that puts a pre-upgrade backup back;
// NAME stands for the backup file the upgrade reports.
func restoreCommandFor(program, dataDir string) string {
	return "sudo systemctl stop " + program + " && sudo " + program + " restore-db " + filepath.Join(dataDir, cpbackup.DirName, "NAME")
}

func onOff(b bool) string {
	if b {
		return "on, restored to a scratch copy and checked before the swap"
	}
	return "off"
}

// verifyBackupEnabled reads the live setting; an unreadable database leaves the safe default on.
func verifyBackupEnabled(ctx context.Context, live string) bool {
	db, err := store.Open(ctx, live)
	if err != nil {
		return true
	}
	defer func() { _ = db.Close() }()
	return runtimesettings.New(db, nil).Bool(ctx, runtimesettings.KeyUpgradeVerifyBackup)
}

// soakWindow reads the live soak setting; an unreadable database means the default.
func soakWindow(ctx context.Context, live string) time.Duration {
	secs := 120
	if db, err := store.Open(ctx, live); err == nil {
		defer func() { _ = db.Close() }()
		secs = runtimesettings.New(db, nil).Int(ctx, runtimesettings.KeyUpgradeSoakSeconds)
	}
	return time.Duration(secs) * time.Second
}

// fallbackReleaseURLs reads the live ordered fallback download bases (the single legacy
// setting first); an unreadable database means no fallback.
func fallbackReleaseURLs(ctx context.Context, live string) []string {
	db, err := store.Open(ctx, live)
	if err != nil {
		return nil
	}
	defer func() { _ = db.Close() }()
	var out []string
	for _, e := range runtimesettings.FallbackMirrorsFrom(ctx, runtimesettings.New(db, nil)) {
		out = append(out, e.Base)
	}
	return out
}
