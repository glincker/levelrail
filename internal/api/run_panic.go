package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/store"
)

// panicRunMessage is the row error after a recovered panic; the panic value stays out of the row.
const panicRunMessage = "the run stopped after an internal error, see the server log"

// panicRowScan bounds the newest rows searched for a run that has no lookup by id.
const panicRowScan = 50

func panicFinishedAt() string { return time.Now().UTC().Format(time.RFC3339) }

func (rt *Router) logPanicRowError(id string, err error) {
	// ref: 7b852b0ebdfd
	if err != nil {
		rt.logger.Error("api: mark panicked run failed", slog.String("id", id), slog.String("error", err.Error()))
	}
}

// The fail helpers write only a row still marked running, so a saved result is kept.
func (rt *Router) failBackupRun(id string) {
	st, ok := rt.backupHistory.(interface {
		FinishBackupHistory(ctx context.Context, id, status string, sizeBytes int64, checksum, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	h, err := rt.backupHistory.GetBackupHistory(ctx, id)
	if err == nil && h.Status == store.BackupStatusRunning {
		err = st.FinishBackupHistory(ctx, id, store.BackupStatusFailed, 0, "", panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failBackupVerification(historyID, id string) {
	st, ok := rt.backupVerifications.(interface {
		FinishBackupVerification(ctx context.Context, id, status string, checksumMatch, sizeMatch, formatValid bool, downloadedBytes int64, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	runs, err := rt.backupVerifications.ListBackupVerifications(ctx, historyID, panicRowScan)
	for _, run := range runs {
		if run.ID == id && run.Status == store.BackupVerificationStatusRunning {
			err = st.FinishBackupVerification(ctx, id, store.BackupVerificationStatusFailed, false, false, false, 0, panicRunMessage, panicFinishedAt())
		}
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failComposeBackupRun(id string) {
	st, ok := rt.composeDBBackups.(interface {
		GetComposeServiceBackupRun(ctx context.Context, id string) (store.ComposeServiceBackupRun, error)
		FinishComposeServiceBackupRun(ctx context.Context, id, status string, sizeBytes int64, checksum, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	run, err := st.GetComposeServiceBackupRun(ctx, id)
	if err == nil && run.Status == store.BackupStatusRunning {
		err = st.FinishComposeServiceBackupRun(ctx, id, store.BackupStatusFailed, 0, "", panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failRestoreRun(id string) {
	st, ok := rt.restoreHistory.(interface {
		FinishRestoreHistory(ctx context.Context, id, status, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	h, err := rt.restoreHistory.GetRestoreHistory(ctx, id)
	if err == nil && h.Status == store.BackupStatusRunning {
		err = st.FinishRestoreHistory(ctx, id, store.BackupStatusFailed, panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failCloneRestoreRun(id string) {
	st, ok := rt.cloneRestoreHistory.(interface {
		GetCloneRestore(ctx context.Context, id string) (store.CloneRestore, error)
		FinishCloneRestore(ctx context.Context, id, status, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	run, err := st.GetCloneRestore(ctx, id)
	if errors.Is(err, store.ErrCloneRestoreNotFound) {
		return
	}
	if err == nil && run.Status == store.BackupStatusRunning {
		err = st.FinishCloneRestore(ctx, id, store.BackupStatusFailed, panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failVolumeCloneRestoreRun(id string) {
	st, ok := rt.volumeCloneRestoreHistory.(interface {
		GetVolumeCloneRestore(ctx context.Context, id string) (store.VolumeCloneRestore, error)
		FinishVolumeCloneRestore(ctx context.Context, id, status, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	run, err := st.GetVolumeCloneRestore(ctx, id)
	if err == nil && run.Status == store.BackupStatusRunning {
		err = st.FinishVolumeCloneRestore(ctx, id, store.BackupStatusFailed, panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failBaseBackupRun(database, id string) {
	st, ok := rt.baseBackupHistory.(interface {
		FinishBaseBackupHistory(ctx context.Context, id, status string, sizeBytes int64, lsn, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	runs, err := rt.baseBackupHistory.ListBaseBackupHistory(ctx, database)
	for _, run := range runs {
		if run.ID == id && run.Status == store.BackupStatusRunning {
			err = st.FinishBaseBackupHistory(ctx, id, store.BackupStatusFailed, 0, "", panicRunMessage, panicFinishedAt())
		}
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failPITRRestoreRun(database, id string) {
	st, ok := rt.pitrRestoreHistory.(interface {
		FinishPITRRestoreHistory(ctx context.Context, id, status, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	runs, err := rt.pitrRestoreHistory.ListPITRRestoreHistory(ctx, database)
	for _, run := range runs {
		if run.ID == id && run.Status == store.BackupStatusRunning {
			err = st.FinishPITRRestoreHistory(ctx, id, store.BackupStatusFailed, panicRunMessage, panicFinishedAt())
		}
	}
	rt.logPanicRowError(id, err)
}

func (rt *Router) failMajorUpgradeRun(id string) {
	st, ok := rt.majorUpgrades.(interface {
		FinishMajorUpgrade(ctx context.Context, id, status, errMsg, finishedAt string) error
	})
	if !ok {
		return
	}
	ctx := context.Background()
	u, err := rt.majorUpgrades.GetMajorUpgrade(ctx, id)
	if err == nil && u.Status == store.BackupStatusRunning {
		err = st.FinishMajorUpgrade(ctx, id, store.BackupStatusFailed, panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(id, err)
}

// failBranchRow moves a branch still being built or reset to failed.
func (rt *Router) failBranchRow(name string) {
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return
	}
	ctx := context.Background()
	b, err := bs.GetDatabaseBranch(ctx, name)
	if err == nil {
		switch b.State {
		case dbbranch.StateReady, dbbranch.StateFailed, dbbranch.StateExpiring, dbbranch.StateDeleting:
			return
		}
		err = dbbranch.Move(ctx, bs, b.ID, b.State, dbbranch.StateFailed, panicRunMessage, panicFinishedAt())
	}
	rt.logPanicRowError(name, err)
}
