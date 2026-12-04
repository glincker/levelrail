package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var clonesFilling sync.Map

// ClaimCloneFill marks a new database as being filled by a clone; ok is false when it already is.
func ClaimCloneFill(name string) (release func(), ok bool) {
	// ref: 1a53273531d0
	if _, held := clonesFilling.LoadOrStore(name, true); held {
		return nil, false
	}
	var once sync.Once
	return func() { once.Do(func() { clonesFilling.Delete(name) }) }, true
}

// CloneFilling reports whether a clone is filling the named database.
func CloneFilling(name string) bool {
	_, held := clonesFilling.Load(name)
	return held
}

// cloneJournal keeps enough on a running history row to clean up after a control plane restart.
type cloneJournal interface {
	NotePITRRestoreHistory(ctx context.Context, id, note string) error
	ListRunningPITRRestoreHistory(ctx context.Context) ([]store.PITRRestoreHistory, error)
}

const (
	cloneNotePrefix = "clone into new database "
	clonePreparing  = "preparing"
	cloneFilling    = "filling"
)

func cloneNote(newName, phase string) string { return cloneNotePrefix + newName + ": " + phase }

func cloneLeftover(newName string) string {
	return fmt.Sprintf("; the new database %q is left stopped without restored data, delete it before retrying", newName)
}

// RecoverInterruptedClones fails clones a previous process left running and removes the volumes they created.
// It claims each one before returning; the cleanup itself runs in the background. Call it once at boot.
func (r *PITRRunner) RecoverInterruptedClones(ctx context.Context, logger *slog.Logger, containerName func(string) string) (wait func()) {
	var wg sync.WaitGroup
	journal, jok := r.Store.(cloneJournal)
	vols, vok := r.Runtime.(cloneVolumes)
	if !jok || !vok {
		return wg.Wait
	}
	running, err := journal.ListRunningPITRRestoreHistory(ctx)
	if err != nil {
		logger.Error("backup: list interrupted clones failed", slog.String("error", err.Error()))
		return wg.Wait
	}
	for _, h := range running {
		rest, isClone := strings.CutPrefix(h.Error, cloneNotePrefix)
		newName, phase, found := strings.Cut(rest, ": ")
		if !isClone || !found {
			continue
		}
		release, ok := ClaimCloneFill(newName)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer release()
			msg := "interrupted by a control plane restart" + cloneLeftover(newName)
			if phase == cloneFilling {
				if err := r.discardInterrupted(ctx, vols, newName, containerName(newName)); err != nil {
					msg = "interrupted by a control plane restart; " + err.Error()
				}
			}
			if err := r.Store.FinishPITRRestoreHistory(context.WithoutCancel(ctx), h.ID, store.BackupStatusFailed, msg, r.now().UTC().Format(time.RFC3339)); err != nil {
				logger.Error("backup: fail interrupted clone", slog.String("id", h.ID), slog.String("error", err.Error()))
			}
		}()
	}
	return wg.Wait
}

func (r *PITRRunner) discardInterrupted(ctx context.Context, vols cloneVolumes, newName, container string) error {
	var created []string
	for _, name := range []string{"db-" + newName + "-pitr-staging", "db-" + newName + "-data"} {
		exists, err := vols.VolumeExists(ctx, name)
		if err != nil {
			return fmt.Errorf("cleanup: check volume %q: %w", name, err)
		}
		if exists {
			created = append(created, name)
		}
	}
	err := r.discardClone(ctx, vols, pitrClone{newName: newName, newContainer: container}, created)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		// The row is already gone, so only the volumes are left to remove.
		var errs []error
		for _, name := range created {
			errs = append(errs, vols.RemoveVolume(ctx, name))
		}
		return errors.Join(errs...)
	}
	return err
}
