package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// States of a target's storage check.
const (
	storageCheckNone    = "none"
	storageCheckRunning = "running"
	storageCheckDone    = "done"
	storageCheckFailed  = "failed"
)

// storageCheckStore is the record side of the check, read from the backup target store.
type storageCheckStore interface {
	backup.StorageRecords
	backup.VolumePolicyLookup
	ListBackupObjectRows(ctx context.Context) ([]store.BackupObjectRow, error)
	ListBackupTombstonesForTarget(ctx context.Context, targetID string) ([]store.BackupTombstone, error)
}

// storageProviderOpener is implemented by the target tester, which already holds the credentials.
type storageProviderOpener interface {
	StorageProvider(ctx context.Context, targetID string) (backup.StorageProvider, error)
}

type storageCheckRun struct {
	state     string
	startedAt time.Time
	err       string
	report    *backup.StorageReport
	cleaning  bool
}

// storageCheckState keeps the last check per target. The zero value is ready.
type storageCheckState struct {
	mu   sync.Mutex
	runs map[string]*storageCheckRun
}

type storageCheckResource struct {
	TargetID   string                `json:"target_id"`
	TargetName string                `json:"target_name"`
	State      string                `json:"state"`
	StartedAt  string                `json:"started_at,omitempty"`
	Error      string                `json:"error,omitempty"`
	Report     *backup.StorageReport `json:"report,omitempty"`
}

func (s *storageCheckState) resource(t store.BackupTarget) storageCheckResource {
	// ref: 4766e481db0f
	s.mu.Lock()
	defer s.mu.Unlock()
	out := storageCheckResource{TargetID: t.ID, TargetName: t.Name, State: storageCheckNone}
	if run := s.runs[t.ID]; run != nil {
		out.State, out.Error, out.Report = run.state, run.err, run.report
		out.StartedAt = run.startedAt.UTC().Format(time.RFC3339)
	}
	return out
}

// storageCheckTarget loads the target and its record store, writing the refusal itself.
func (rt *Router) storageCheckTarget(w http.ResponseWriter, r *http.Request) (store.BackupTarget, storageCheckStore, bool) {
	if rt.refuseHiddenTargetWrite(w, r) {
		return store.BackupTarget{}, nil, false
	}
	id := r.PathValue("id")
	target, err := rt.userBackupTarget(r.Context(), id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return store.BackupTarget{}, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: storage check: load target failed", err, slog.String("id", id))
		return store.BackupTarget{}, nil, false
	}
	records, ok := rt.backupTargets.(storageCheckStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "the storage check is not available on this control plane")
		return store.BackupTarget{}, nil, false
	}
	return target, records, true
}

func (rt *Router) storageProvider(w http.ResponseWriter, r *http.Request, id string) (backup.StorageProvider, bool) {
	opener, ok := rt.backupTargetTester.(storageProviderOpener)
	if !ok || rt.backupTargetTester == nil {
		writeError(w, http.StatusNotImplemented, "the storage check is not configured on this control plane (no master key set)")
		return nil, false
	}
	provider, err := opener.StorageProvider(r.Context(), id)
	if errors.Is(err, backup.ErrStorageCheckUnsupported) {
		writeError(w, http.StatusUnprocessableEntity, "the storage check is not supported for this kind of target, S3 compatible targets only")
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, backupTargetTestErrorMessage(err))
		return nil, false
	}
	return provider, true
}

func (rt *Router) storageLimits(ctx context.Context) backup.StorageLimits {
	s := rt.runtimeSettings
	return backup.StorageLimits{
		OrphanMinAge: s.Duration(ctx, runtimesettings.KeyBackupStorageOrphanMinAge),
		MaxObjects:   s.Int(ctx, runtimesettings.KeyBackupStorageMaxObjects),
		MaxItems:     storageCheckMaxItems,
	}
}

// A response size bound, not a tunable: removable items sort first, so another run reaches the rest.
const storageCheckMaxItems = 1000

// handleGetStorageCheck shows the last check of a backup storage.
func (rt *Router) handleGetStorageCheck(w http.ResponseWriter, r *http.Request) {
	target, _, ok := rt.storageCheckTarget(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, rt.storageChecks.resource(target))
}

// handleStartStorageCheck compares a backup storage with the known backups. It only reads.
func (rt *Router) handleStartStorageCheck(w http.ResponseWriter, r *http.Request) {
	target, records, ok := rt.storageCheckTarget(w, r)
	if !ok {
		return
	}
	provider, ok := rt.storageProvider(w, r, target.ID)
	if !ok {
		return
	}
	cooldown := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyBackupStorageCooldown)
	limit := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyBackupStorageTimeLimit)
	limits := rt.storageLimits(r.Context())
	now := time.Now()

	st := &rt.storageChecks
	st.mu.Lock()
	prev := st.runs[target.ID]
	switch {
	case prev != nil && (prev.state == storageCheckRunning || prev.cleaning):
		st.mu.Unlock()
		writeJSON(w, http.StatusAccepted, st.resource(target))
		return
	case prev != nil && now.Sub(prev.startedAt) < cooldown:
		st.mu.Unlock()
		writeError(w, http.StatusTooManyRequests, "this target was checked a moment ago, try again shortly")
		return
	}
	if st.runs == nil {
		st.runs = map[string]*storageCheckRun{}
	}
	run := &storageCheckRun{state: storageCheckRunning, startedAt: now}
	if prev != nil {
		run.report = prev.report
	}
	st.runs[target.ID] = run
	st.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), limit)
	go func() {
		defer cancel()
		report, err := runStorageCheck(ctx, provider, records, target.ID, limits)
		st.mu.Lock()
		defer st.mu.Unlock()
		if err != nil {
			rt.logger.Warn("api: storage check failed", slog.String("target_id", target.ID), slog.String("error", err.Error()))
			run.state, run.err, run.report = storageCheckFailed, backupTargetTestErrorMessage(err), nil
			return
		}
		run.state, run.report = storageCheckDone, &report
	}()
	writeJSON(w, http.StatusAccepted, st.resource(target))
}

func runStorageCheck(ctx context.Context, p backup.StorageProvider, records storageCheckStore, targetID string, lim backup.StorageLimits) (backup.StorageReport, error) {
	rows, err := records.ListBackupObjectRows(ctx)
	if err != nil {
		return backup.StorageReport{}, err
	}
	tombstones, err := records.ListBackupTombstonesForTarget(ctx, targetID)
	if err != nil {
		return backup.StorageReport{}, err
	}
	report, err := backup.BuildStorageReport(ctx, p, backup.StorageInputs{TargetID: targetID, Rows: rows, Tombstones: tombstones}, lim, time.Now())
	if err == nil && len(report.Missing) > 0 {
		confirmMissing(ctx, records, targetID, &report)
	}
	return report, err
}

// confirmMissing drops backups that retention or a user removed while the storage was being listed.
// If the records cannot be read again, nothing is reported as missing.
func confirmMissing(ctx context.Context, records storageCheckStore, targetID string, report *backup.StorageReport) {
	rows, err := records.ListBackupObjectRows(ctx)
	if err != nil {
		report.Missing, report.MissingChecked, report.MissingTruncated = []backup.StorageMissing{}, false, false
		return
	}
	recorded := map[[2]string]bool{}
	for _, r := range rows {
		if r.TargetID == targetID && r.Status == store.BackupStatusSucceeded {
			recorded[[2]string{r.HistoryID, r.Key}] = true
		}
	}
	report.Missing = slices.DeleteFunc(report.Missing, func(m backup.StorageMissing) bool {
		return !recorded[[2]string{m.HistoryID, m.Key}]
	})
}
