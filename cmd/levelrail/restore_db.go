package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/integrity"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgradehistory"
)

// preMigrateSnapshotHook snapshots an existing database before pending
// migrations run. A failed snapshot is logged, not fatal, so a full disk
// cannot stop an upgrade the operator asked for.
func preMigrateSnapshotHook(dataDir string) store.PreMigrateHook {
	return observedPreMigrateSnapshotHook(dataDir, nil)
}

// observedPreMigrateSnapshotHook is preMigrateSnapshotHook that also reports
// the schema it migrated from and the snapshot it took into obs, for the
// upgrade history row of this boot.
func observedPreMigrateSnapshotHook(dataDir string, obs *upgradehistory.Observed) store.PreMigrateHook {
	return func(ctx context.Context, db *store.DB, from, to int) {
		if obs != nil {
			obs.SchemaBefore = from
		}
		logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
		info, err := cpbackup.NewManager(db, dataDir).CreateAutomatic(ctx)
		if err != nil {
			logger.Error("pre-migration snapshot failed, continuing with migration", slog.Int("from_version", from), slog.Int("to_version", to), slog.String("error", err.Error()))
			return
		}
		if obs != nil {
			obs.BackupName = info.Name
		}
		logger.Info("pre-migration snapshot taken", slog.String("name", info.Name), slog.Int("from_version", from), slog.Int("to_version", to))
	}
}

// referencedSnapshots names the backups an unfinished upgrade or a staged restore still points at.
func referencedSnapshots(dataDir string) ([]string, error) {
	running, err := selfupgrade.NewJournal(dataDir).RunningStrict()
	if err != nil {
		return nil, fmt.Errorf("read upgrade journal: %w", err)
	}
	pending, err := integrity.ReadPending(dataDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, a := range running {
		names = append(names, a.BackupName)
	}
	if pending != nil {
		names = append(names, pending.Name)
	}
	return names, nil
}

// runRestoreDB implements "levelrail restore-db <file>": an offline swap of
// the control plane database for a verified backup. The current database is
// kept beside it as a timestamped .before-restore copy.
func runRestoreDB(ctx context.Context, args []string, dataDir string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: levelrail restore-db <backup-file>")
	}
	src := args[0]

	_, _ = fmt.Fprintln(stdout, "WARNING: stop the control plane before restoring. Restoring under a running server corrupts state.")

	var aside string
	var version int
	_, err := swapWithHold(dataDir, orphans.HoldKindRestoreDB, backupTimeFromName(src), func() error {
		var swapErr error
		aside, version, swapErr = integrity.Swap(ctx, dataDir, storeFilename, src, time.Now())
		return swapErr
	})
	if err != nil {
		return err
	}
	if aside != "" {
		_, _ = fmt.Fprintf(stdout, "current database kept as %s\n", aside)
	}
	live := filepath.Join(dataDir, storeFilename)
	_, _ = fmt.Fprintf(stdout, "restored %s (schema version %d) to %s\n", src, version, live)
	_, _ = fmt.Fprintln(stdout, "The master key is not part of a backup: secrets stay readable only with the master key that encrypted them.")
	printUnknownContainers(ctx, stdout, live, false)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // operator-supplied CLI argument
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // operator-controlled data dir
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
