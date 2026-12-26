package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/semver"
)

// recordRollbackHold stops automatic updates from reinstalling a release that was rolled back by hand.
// A failure only warns: the rollback itself already succeeded.
func recordRollbackHold(ctx context.Context, live, left, to string, logger *slog.Logger) {
	// ref: c02fb7bcd450
	left, to = releaseTag(left), releaseTag(to)
	if cmp, ok := semver.Compare(left, to); !ok || cmp <= 0 {
		return
	}
	if err := writeRollbackHold(ctx, live, left, time.Now()); err != nil {
		logger.Warn("automatic updates may reinstall the release you left, turn them off or check the upgrade policy",
			slog.String("version", left), slog.String("error", err.Error()))
	}
}

func releaseTag(v string) string { return "v" + strings.TrimPrefix(v, "v") }

// writeRollbackHold uses plain SQL: store.Open would migrate the database past the restored release.
func writeRollbackHold(ctx context.Context, live, tag string, now time.Time) error {
	db, err := sql.Open("sqlite", "file:"+live+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()
	id, err := store.NewAuditEntryID()
	if err != nil {
		return err
	}
	at := now.UTC().Format(time.RFC3339)
	const reason = "rolled back by hand"
	// The restored release may already have scheduled it again while it was coming up.
	if _, err := db.ExecContext(ctx, `UPDATE upgrade_schedules SET state = ?, last_reason = ?, finished_at = ?, updated_at = ?
		WHERE source = ? AND target_version = ? AND state IN (?, ?)`,
		store.UpgradeScheduleFailed, reason, at, at, store.UpgradeSourceAuto, tag,
		store.UpgradeSchedulePending, store.UpgradeScheduleBlocked); err != nil {
		return fmt.Errorf("hold scheduled upgrade: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO upgrade_schedules
		(id, target_version, source, mode, run_at, retry_until, state, created_by, created_at, updated_at, last_reason, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"hold-"+id, tag, store.UpgradeSourceAuto, store.UpgradeModeWindow, at, at, store.UpgradeScheduleFailed,
		"host rollback", at, at, reason, at); err != nil {
		return fmt.Errorf("record held release: %w", err)
	}
	return nil
}
