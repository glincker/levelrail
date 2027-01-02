package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// heldRestoreJournal lists the restores a previous process left with an unsettled data volume.
type heldRestoreJournal interface {
	ListHeldPITRRestores(ctx context.Context) ([]store.PITRRestoreHistory, error)
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	StopPITRFork(ctx context.Context, id, databaseName string) error
	FinishHeldPITRRestore(ctx context.Context, id, databaseName string, resume bool, status, errMsg, finishedAt string) error
}

// errHoldStays marks a state that trying again cannot settle.
var errHoldStays = errors.New("the previous data is kept")

// RecoverHeldRestores settles in-place restores a previous process was cut off in: a database that was promoted keeps
// its data, any other gets the data from before the restore back. What cannot be proven stays held, with its copy.
// It claims each database before returning; the work runs in the background. Call it once at boot.
func (r *PITRRunner) RecoverHeldRestores(ctx context.Context, logger *slog.Logger, containerName func(string) string) (wait func()) {
	// ref: d0143ee6ce72
	var wg sync.WaitGroup
	journal, jok := r.Store.(heldRestoreJournal)
	vols, vok := r.Runtime.(cloneVolumes)
	if !jok || !vok {
		return wg.Wait
	}
	held, err := journal.ListHeldPITRRestores(ctx)
	if err != nil {
		logger.Error("backup: list unsettled point-in-time restores failed", slog.String("error", err.Error()))
		return wg.Wait
	}
	for _, h := range held {
		container := containerName(h.DatabaseName)
		lockCtx, release, err := LockRestore(ctx, container)
		if err != nil {
			logger.Error("backup: unsettled point-in-time restore is busy", slog.String("id", h.ID), slog.String("error", err.Error()))
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer release()
			if err := r.settleHeldRetrying(lockCtx, journal, vols, h, container); err != nil {
				logger.Error("backup: point-in-time restore is still not settled", slog.String("id", h.ID), slog.String("database", h.DatabaseName),
					slog.String("previous_data_volume", h.SafetyVolume), slog.String("error", err.Error()))
			}
		}()
	}
	return wg.Wait
}

// settleHeldRetrying tries again for a while, since the server of the database may connect later than this process.
func (r *PITRRunner) settleHeldRetrying(ctx context.Context, journal heldRestoreJournal, vols cloneVolumes, h store.PITRRestoreHistory, container string) error {
	deadline := time.Now().Add(r.startupTimeout())
	for {
		err := r.settleHeld(ctx, journal, vols, h, container)
		if err == nil || errors.Is(err, errHoldStays) || !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.pollInterval()):
		}
	}
}

func (r *PITRRunner) settleHeld(ctx context.Context, journal heldRestoreJournal, vols cloneVolumes, h store.PITRRestoreHistory, container string) error {
	d, err := journal.GetDesiredDatabase(ctx, h.DatabaseName)
	if err != nil {
		return fmt.Errorf("read database %q: %w", h.DatabaseName, err)
	}
	// Each try reads the mark again: an earlier one may have got as far as stopping the database.
	if h, err = r.heldRow(ctx, journal, h); err != nil || h.HeldVolume == "" {
		return err
	}
	open := h.ForkState == store.PITRForkOpen
	if open == d.Suspended {
		// Stopped by a person after it started on the new data, or started without the hold being settled.
		return fmt.Errorf("the restore is marked %q but stopped is %v: %w", h.ForkState, d.Suspended, errHoldStays)
	}
	if open {
		promoted, err := r.heldPromoted(ctx, h.HeldVolume, container)
		if err != nil {
			return err
		}
		if promoted {
			return r.finishHeld(ctx, journal, vols, h, store.BackupStatusSucceeded, "")
		}
	}
	copies, err := r.heldCopy(ctx, vols, h)
	if err != nil {
		return err
	}
	if open {
		if err := journal.StopPITRFork(ctx, h.ID, h.DatabaseName); err != nil {
			return fmt.Errorf("stop database %q: %w", h.DatabaseName, err)
		}
		h.ForkState = store.PITRForkStopping
		r.nudge()
	}
	if err := r.waitContainerGone(ctx, container); err != nil {
		return err
	}
	if h.ForkState == store.PITRForkStopping {
		if err := r.undoStoppedFork(ctx, h); err != nil {
			return err
		}
	}
	if err := PutSafetyCopyBack(ctx, r.Runtime, h.HeldVolume, copies[0], copies, nil); err != nil {
		return err
	}
	return r.finishHeld(ctx, journal, vols, h, store.BackupStatusFailed, "interrupted by a control plane restart (the data from before the restore was put back)")
}

// undoStoppedFork looks again now that nothing runs: Postgres may have promoted while it was being stopped. Then it
// is started again on the restored data and both volumes stay, so its writes are not overwritten.
func (r *PITRRunner) undoStoppedFork(ctx context.Context, h store.PITRRestoreHistory) error {
	recovering, err := r.stillRecovering(ctx, h.HeldVolume)
	if err != nil {
		return err
	}
	if recovering {
		return r.Store.UndoPITRFork(ctx, h.ID, h.DatabaseName, r.stamp())
	}
	if err := r.Store.OpenPITRFork(ctx, h.ID, h.DatabaseName, h.ForkedAt); err != nil {
		return fmt.Errorf("start database %q again: %w", h.DatabaseName, err)
	}
	r.nudge()
	return fmt.Errorf("the database may have taken new writes and runs on the restored data: %w", errHoldStays)
}

func (r *PITRRunner) heldRow(ctx context.Context, journal heldRestoreJournal, h store.PITRRestoreHistory) (store.PITRRestoreHistory, error) {
	rows, err := journal.ListHeldPITRRestores(ctx)
	if err != nil {
		return h, err
	}
	for _, row := range rows {
		if row.ID == h.ID {
			return row, nil
		}
	}
	return store.PITRRestoreHistory{}, nil
}

// heldPromoted reports whether the database accepts writes on the restored data. A database that only does not answer
// may have taken writes, so "no" needs proof: Postgres removes recovery.signal when it promotes.
func (r *PITRRunner) heldPromoted(ctx context.Context, volume, container string) (bool, error) {
	waitErr := r.waitContainerRunning(ctx, container)
	if waitErr == nil {
		waitErr = r.waitPromoted(ctx, container)
	}
	if waitErr == nil {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	recovering, err := r.stillRecovering(ctx, volume)
	if err != nil {
		return false, err
	}
	if !recovering {
		return false, fmt.Errorf("%w, the database may have taken new writes: %w", waitErr, errHoldStays)
	}
	return false, nil
}

// stillRecovering reports whether recovery.signal is on the volume, the proof that Postgres has not promoted.
func (r *PITRRunner) stillRecovering(ctx context.Context, volume string) (bool, error) {
	id, err := createVolumeHelper(ctx, r.Runtime, volume, "pitrlook", true)
	if err != nil {
		return false, fmt.Errorf("look at the restored data: %w", err)
	}
	defer func() { _ = docker.RemoveDetached(ctx, r.Runtime, id) }()
	out, err := helperOutput(ctx, r.Runtime, id, "if test -e "+volumeMountPath+"/recovery.signal; then echo recovering; else echo unknown; fi")
	if err != nil {
		return false, fmt.Errorf("look at the restored data: %w", err)
	}
	return strings.TrimSpace(out) == "recovering", nil
}

func (r *PITRRunner) heldCopy(ctx context.Context, vols cloneVolumes, h store.PITRRestoreHistory) ([]SafetyCopy, error) {
	exists, err := vols.VolumeExists(ctx, h.SafetyVolume)
	if err != nil {
		return nil, fmt.Errorf("look for volume %q: %w", h.SafetyVolume, err)
	}
	if !exists {
		return nil, fmt.Errorf("volume %q with the previous data is missing: %w", h.SafetyVolume, errHoldStays)
	}
	copies, err := FindSafetyCopies(ctx, r.Runtime, h.HeldVolume, []string{h.SafetyVolume})
	if err != nil {
		return nil, err
	}
	if len(copies) != 1 || !copies[0].Complete {
		return nil, fmt.Errorf("volume %q is not known to be a complete copy: %w", h.SafetyVolume, errHoldStays)
	}
	return copies, nil
}

// finishHeld records the outcome and ends the hold in one write. Only after that the copy is removed.
func (r *PITRRunner) finishHeld(ctx context.Context, journal heldRestoreJournal, vols cloneVolumes, h store.PITRRestoreHistory, status, msg string) error {
	ctx = context.WithoutCancel(ctx)
	resume := status == store.BackupStatusFailed
	if err := journal.FinishHeldPITRRestore(ctx, h.ID, h.DatabaseName, resume, status, msg, r.stamp()); err != nil {
		return err
	}
	if resume {
		r.nudge()
	}
	if err := EndVolumeWriters(ctx, r.Runtime, []string{h.HeldVolume}); err != nil {
		return err
	}
	return vols.RemoveVolume(ctx, h.SafetyVolume)
}
