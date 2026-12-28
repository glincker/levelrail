package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/store"
)

const rehydrateBackupPageSize = 500

// WithRehydrateStore persists whole-server recovery reports across restarts.
func WithRehydrateStore(s rehydrate.RunStore) Option {
	return func(rt *Router) { rt.rehydrateStore = s }
}

// restoreEmptiedAt reads the restore marker. A rollback keeps the data, so it sets no cutoff.
func restoreEmptiedAt(dataDir string) func() (time.Time, error) {
	return func() (time.Time, error) {
		h, err := orphans.NewHoldStore(dataDir).Read()
		if err != nil || h == nil || h.Kind == orphans.HoldKindRollback || h.Kind == orphans.HoldKindUpgradeRollback {
			return time.Time{}, err
		}
		return h.RestoredAt, nil
	}
}

// restoreMarkedAt reads the restore marker of any kind: a rollback also brings back an old report.
func restoreMarkedAt(dataDir string) func() (time.Time, error) {
	return func() (time.Time, error) {
		h, err := orphans.NewHoldStore(dataDir).Read()
		if err != nil || h == nil {
			return time.Time{}, err
		}
		return h.RestoredAt, nil
	}
}

type rehydrateRequest struct {
	AllowStale bool `json:"allow_stale"`
	// OnlyFailed retries what the last run failed or blocked. Run only.
	OnlyFailed bool `json:"only_failed,omitempty"`
	// Items narrows a retry to these item IDs. Run only.
	Items []string `json:"items,omitempty"`
	// Skip leaves these item IDs out.
	Skip []string `json:"skip,omitempty"`
	// Overwrite names volume item IDs ("all" for every one) that may be replaced although they hold files.
	Overwrite []string `json:"overwrite,omitempty"`
	// StepUp proves the caller is the account owner. Run only.
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

// rehydrateInventory reads databases, volumes and backups through the router's own stores.
type rehydrateInventory struct{ rt *Router }

func (i rehydrateInventory) Databases(ctx context.Context) ([]rehydrate.Database, error) {
	dbs, err := i.rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]rehydrate.Database, 0, len(dbs))
	for _, d := range dbs {
		out = append(out, rehydrate.Database{Name: d.Name, Engine: d.Engine, Stateless: !store.EngineSupportsBackups(d.Engine)})
	}
	return out, nil
}

func (i rehydrateInventory) Volumes(ctx context.Context) ([]rehydrate.Volume, error) {
	svcs, err := i.rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	var out []rehydrate.Volume
	for _, s := range svcs {
		prefix := "app-" + s.Name + "-"
		for _, v := range s.Volumes {
			// A shared volume is already listed under the service that owns it.
			if !strings.HasPrefix(v.Name, prefix) && listedByOwner(svcs, v.Name) {
				continue
			}
			// A volume another app also holds is not restored: it would write into the wrong app's data.
			_, clash := store.ServiceVolumeOwnerConflict(svcs, s.Name, v.Name)
			out = append(out, rehydrate.Volume{App: s.Name, Name: strings.TrimPrefix(v.Name, prefix), NotCovered: clash || !strings.HasPrefix(v.Name, prefix)})
		}
	}
	return out, nil
}

func listedByOwner(svcs []store.DesiredService, dockerVolume string) bool {
	for _, s := range svcs {
		for _, v := range s.Volumes {
			if v.Name == dockerVolume && strings.HasPrefix(v.Name, "app-"+s.Name+"-") {
				return true
			}
		}
	}
	return false
}

func (i rehydrateInventory) Backups(ctx context.Context) ([]rehydrate.Backup, error) {
	var (
		out    []rehydrate.Backup
		before *time.Time
	)
	for {
		page, err := i.rt.backupHistory.ListAllBackupHistory(ctx, rehydrateBackupPageSize, before)
		if err != nil {
			return nil, err
		}
		labels, err := i.backupLabels(ctx, page)
		if err != nil {
			return nil, err
		}
		for _, h := range page {
			// A safety copy holds the very data its restore was replacing.
			if labels[h.ID] == safetyBackupLabel {
				continue
			}
			out = append(out, toRehydrateBackup(h))
		}
		if len(page) < rehydrateBackupPageSize {
			return out, nil
		}
		last, perr := time.Parse(time.RFC3339, page[len(page)-1].StartedAt)
		if perr != nil {
			return out, nil
		}
		before = &last
	}
}

// backupLabels fails closed: unread labels could let a safety copy through.
func (i rehydrateInventory) backupLabels(ctx context.Context, page []store.BackupHistory) (map[string]string, error) {
	ls, ok := i.rt.backupHistory.(backupLabelStore)
	if !ok {
		return nil, nil
	}
	ids := make([]string, len(page))
	for n, h := range page {
		ids[n] = h.ID
	}
	return ls.BackupLabels(ctx, ids)
}

func toRehydrateBackup(h store.BackupHistory) rehydrate.Backup {
	b := rehydrate.Backup{ID: h.ID, Succeeded: h.Status == store.BackupStatusSucceeded, SizeBytes: h.SizeBytes, Empty: h.Empty}
	if h.ResourceKind == store.BackupResourceKindVolume {
		b.Kind, b.App, b.Volume = rehydrate.KindVolume, h.ServiceName, h.VolumeName
	} else {
		b.Kind, b.Database = rehydrate.KindDatabase, h.DatabaseName
	}
	ts := h.FinishedAt
	if ts == "" {
		ts = h.StartedAt
	}
	b.FinishedAt, _ = time.Parse(time.RFC3339, ts)
	return b
}

// rehydrateRestorer drives the same runners the per-resource restore routes use.
type rehydrateRestorer struct{ rt *Router }

func (r rehydrateRestorer) RestoreDatabase(ctx context.Context, d rehydrate.Database, backupID string) (string, error) {
	if r.rt.restoreRunner == nil {
		return "", rehydrate.ErrNotConfigured
	}
	id, err := randomRestoreHistoryID()
	if err != nil {
		return "", err
	}
	return id, r.rt.restoreRunner.RunRestore(ctx, id, d.Name, backupID, d.Engine, databaseContainerName(d.Name))
}

func (r rehydrateRestorer) RestoreVolume(ctx context.Context, v rehydrate.Volume, backupID string) (string, error) {
	if r.rt.serviceVolumeRestoreRunner == nil {
		return "", rehydrate.ErrNotConfigured
	}
	svc, err := r.rt.apps.GetDesiredService(ctx, v.App)
	if err != nil {
		return "", fmt.Errorf("load app %q: %w", v.App, err)
	}
	docker, ok := store.ServiceVolumeDockerName(*svc, v.Name)
	if !ok {
		return "", store.ErrServiceVolumeNotFound
	}
	if err := r.refuseExcludedOverData(ctx, svc.NodeID, docker, backupID); err != nil {
		return "", err
	}
	id, err := randomRestoreHistoryID()
	if err != nil {
		return "", err
	}
	runCtx := backup.WithAppStopper(r.rt.volumeRestoreContext(ctx), r.rt.stopAppForRestore)
	return id, r.rt.serviceVolumeRestoreRunner.RunVolumeRestore(runCtx, id, v.App, v.Name, docker, backupID)
}

// refuseExcludedOverData keeps an unattended run from wiping live files its backup left out.
// A volume that cannot be checked counts as holding data.
func (r rehydrateRestorer) refuseExcludedOverData(ctx context.Context, nodeID, dockerVolume, backupID string) error {
	excluded, err := r.rt.backupExcludedPaths(ctx, backupID)
	if err != nil {
		return fmt.Errorf("load what backup %q left out: %w", backupID, err)
	}
	if len(excluded) == 0 {
		return nil
	}
	left := strings.Join(excluded, ", ")
	if r.rt.execRuntime == nil {
		return fmt.Errorf("the backup left out %s and the volume cannot be checked for data, restore it from the app instead", left)
	}
	node, err := r.rt.execRuntime(nodeID)
	if err != nil {
		return fmt.Errorf("the backup left out %s and the node holding the volume cannot be reached: %w", left, err)
	}
	empty, err := backup.VolumeEmpty(ctx, node, dockerVolume)
	if err != nil {
		return fmt.Errorf("the backup left out %s and the volume could not be checked for data: %w", left, err)
	}
	if !empty {
		return fmt.Errorf("the volume already has files and the backup left out %s, restore it from the app to confirm losing the files there", left)
	}
	return nil
}

func (rt *Router) rehydrateInit() (*rehydrate.Service, error) {
	rt.rehydrateOnce.Do(func() {
		cfg, err := rehydrate.ConfigFromEnv(os.LookupEnv)
		if err != nil {
			rt.rehydrateErr = err
			return
		}
		svc := &rehydrate.Service{Inventory: rehydrateInventory{rt}, Config: cfg, Logger: rt.logger, Apps: rehydrateApps{rt}}
		if rt.restoreRunner != nil || rt.serviceVolumeRestoreRunner != nil {
			svc.Restorer = rehydrateRestorer{rt}
		}
		if rt.rehydrateStore != nil {
			svc.Store = rt.rehydrateStore
		}
		if rt.dataDir != "" {
			svc.EmptiedAt, svc.RestoredAt = restoreEmptiedAt(rt.dataDir), restoreMarkedAt(rt.dataDir)
		}
		rt.rehydrateSvc = svc
	})
	return rt.rehydrateSvc, rt.rehydrateErr
}

func (rt *Router) rehydrateService(w http.ResponseWriter) (*rehydrate.Service, bool) {
	svc, err := rt.rehydrateInit()
	if err != nil {
		rt.internalError(w, "api: rehydrate service unavailable", err)
		return nil, false
	}
	return svc, true
}

// decodeRehydrateRequest accepts an empty body; anything it cannot fully read is a 400, never a full restore.
func decodeRehydrateRequest(w http.ResponseWriter, r *http.Request) (rehydrateRequest, bool) {
	var req rehydrateRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(&req)
	if errors.Is(err, io.EOF) {
		return req, true
	}
	if err != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		writeError(w, http.StatusBadRequest, "body must be empty or one JSON object with allow_stale, only_failed, items, skip, overwrite and step_up")
		return req, false
	}
	return req, true
}

// handleRehydratePlan handles POST /api/v1/control-plane/rehydrate/plan: a dry run that restores nothing.
func (rt *Router) handleRehydratePlan(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.rehydrateService(w)
	if !ok {
		return
	}
	req, ok := decodeRehydrateRequest(w, r)
	if !ok {
		return
	}
	rep, err := svc.Plan(r.Context(), rehydrate.PlanOptions{AllowStale: req.AllowStale, Skip: req.Skip, Overwrite: req.Overwrite, BytesPerSecond: rt.measuredRestoreThroughput(r.Context())})
	if err != nil {
		rt.internalError(w, "api: rehydrate plan failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

const (
	msgRehydrateAdmin  = "only an instance admin can recover data"
	rehydrateStepUpApp = "data-recovery"
)

// handleRehydrateRun handles POST /api/v1/control-plane/rehydrate/run: starts the restores and returns 202.
// It overwrites live data, so it needs a human instance admin who proves who they are.
func (rt *Router) handleRehydrateRun(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.rehydrateService(w)
	if !ok {
		return
	}
	req, ok := decodeRehydrateRequest(w, r)
	if !ok || !rt.hostAdminCaller(w, r, msgRehydrateAdmin) {
		return
	}
	if len(req.Items) > 0 && !req.OnlyFailed {
		writeError(w, http.StatusBadRequest, "items only works together with only_failed")
		return
	}
	if !rt.stepUpOwnerOnce(w, r, req.StepUp, rehydrateStepUpApp, "recover data", "data recovery") {
		return
	}
	rep, err := svc.Start(r.Context(), rehydrate.PlanOptions{AllowStale: req.AllowStale, OnlyFailed: req.OnlyFailed, Only: req.Items, Skip: req.Skip, Overwrite: req.Overwrite, BytesPerSecond: rt.measuredRestoreThroughput(r.Context())})
	switch {
	case errors.Is(err, rehydrate.ErrNotConfigured):
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
	case errors.Is(err, rehydrate.ErrNothingToRetry):
		writeError(w, http.StatusConflict, "the last run left nothing to retry")
	case errors.Is(err, rehydrate.ErrBusy):
		writeError(w, http.StatusConflict, "a rehydrate run is already in progress")
	case err != nil:
		rt.internalError(w, "api: rehydrate run failed", err, slog.String("op", "start"))
	default:
		writeJSON(w, http.StatusAccepted, rep)
	}
}

// handleRehydrateReport handles GET /api/v1/control-plane/rehydrate/report: the live or last DR report.
func (rt *Router) handleRehydrateReport(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.rehydrateService(w)
	if !ok {
		return
	}
	rep, found, err := svc.Report(r.Context())
	if err != nil {
		rt.internalError(w, "api: rehydrate report failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no rehydrate run has been started yet")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
