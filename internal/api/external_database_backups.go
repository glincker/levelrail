package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const externalBackupListLimit = 30

// ExternalDBBackupStore is the persistence behind external database backups.
type ExternalDBBackupStore interface {
	UpsertExternalDatabaseBackup(ctx context.Context, b store.ExternalDatabaseBackup) error
	GetExternalDatabaseBackup(ctx context.Context, name string) (*store.ExternalDatabaseBackup, error)
	DeleteExternalDatabaseBackup(ctx context.Context, name string) error
	GetExternalDatabaseBackupRun(ctx context.Context, name, id string) (*store.ExternalDatabaseBackupRun, error)
	ListExternalDatabaseBackupRuns(ctx context.Context, name string, limit int) ([]store.ExternalDatabaseBackupRun, error)
}

// ExternalDBBackupRunner dumps external databases and tests their restores.
type ExternalDBBackupRunner interface {
	Run(ctx context.Context, runID, name, targetID string) error
	RestoreTest(ctx context.Context, run store.ExternalDatabaseBackupRun) error
}

// WithExternalDBBackups enables backups of external databases.
func WithExternalDBBackups(st ExternalDBBackupStore, runner ExternalDBBackupRunner) Option {
	// ref: 4cccaf4b7bb5
	return func(rt *Router) { rt.externalDBBackups, rt.externalDBBackupRunner = st, runner }
}

type externalBackupSchedule struct {
	TargetID   string `json:"target_id"`
	Schedule   string `json:"schedule"`
	Timezone   string `json:"timezone,omitempty"`
	Retain     int    `json:"retain,omitempty"`
	RetainDays int    `json:"retain_days,omitempty"`
	Paused     bool   `json:"paused,omitempty"`
}

type externalBackupRun struct {
	ID         string `json:"id"`
	TargetID   string `json:"target_id"`
	ObjectKey  string `json:"object_key,omitempty"`
	Status     string `json:"status"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	TestStatus string `json:"test_status,omitempty"`
	TestDetail string `json:"test_detail,omitempty"`
	TestedAt   string `json:"tested_at,omitempty"`
}

type externalBackupList struct {
	Schedule *externalBackupSchedule `json:"schedule,omitempty"`
	Runs     []externalBackupRun     `json:"runs"`
}

type externalBackupTrigger struct {
	TargetID string `json:"target_id,omitempty"`
}

func toExternalBackupRun(r store.ExternalDatabaseBackupRun) externalBackupRun {
	return externalBackupRun{
		ID: r.ID, TargetID: r.TargetID, ObjectKey: r.ObjectKey, Status: r.Status, SizeBytes: r.SizeBytes,
		Error: r.Error, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		TestStatus: r.TestStatus, TestDetail: r.TestDetail, TestedAt: r.TestedAt,
	}
}

// externalBackupSubject loads the external database, answering for a disabled feature too.
func (rt *Router) externalBackupSubject(w http.ResponseWriter, r *http.Request) (*store.ExternalDatabase, bool) {
	if rt.externalDBBackups == nil || rt.externalDBBackupRunner == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return nil, false
	}
	return rt.loadExternalDatabase(w, r)
}

func (rt *Router) externalBackupScheduleOf(ctx context.Context, name string) (*store.ExternalDatabaseBackup, error) {
	s, err := rt.externalDBBackups.GetExternalDatabaseBackup(ctx, name)
	if errors.Is(err, store.ErrExternalBackupNotFound) {
		return nil, nil
	}
	return s, err
}

// handleListExternalDatabaseBackups lists backups of an external database.
// handleListExternalDatabaseBackups handles GET /api/v1/external-databases/{name}/backups.
func (rt *Router) handleListExternalDatabaseBackups(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.externalBackupSubject(w, r)
	if !ok {
		return
	}
	s, err := rt.externalBackupScheduleOf(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: list external backups: load schedule failed", err, slog.String("name", d.Name))
		return
	}
	runs, err := rt.externalDBBackups.ListExternalDatabaseBackupRuns(r.Context(), d.Name, externalBackupListLimit)
	if err != nil {
		rt.internalError(w, "api: list external backups failed", err, slog.String("name", d.Name))
		return
	}
	out := externalBackupList{Runs: make([]externalBackupRun, 0, len(runs))}
	if s != nil {
		out.Schedule = &externalBackupSchedule{
			TargetID: s.TargetID, Schedule: s.Schedule, Timezone: s.Timezone,
			Retain: s.Retain, RetainDays: s.RetainDays, Paused: s.Paused,
		}
	}
	for _, run := range runs {
		out.Runs = append(out.Runs, toExternalBackupRun(run))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetExternalDatabaseBackupSchedule handles PUT .../backup-schedule.
func (rt *Router) handleSetExternalDatabaseBackupSchedule(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.externalBackupSubject(w, r)
	if !ok {
		return
	}
	var req externalBackupSchedule
	if !decodeReq(w, r, &req) {
		return
	}
	if !validateBackupScheduleRequest(w, req.TargetID, req.Schedule, req.Retain, req.RetainDays) {
		return
	}
	if _, err := cronexpr.LoadZone(req.Timezone); err != nil {
		writeError(w, http.StatusBadRequest, "invalid timezone: use an IANA name such as Europe/Berlin")
		return
	}
	old, err := rt.externalBackupScheduleOf(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: set external backup schedule: load failed", err, slog.String("name", d.Name))
		return
	}
	assigned := ""
	if old != nil {
		assigned = old.TargetID
	}
	if !rt.loadBackupTarget(w, r, req.TargetID, "api: set external backup schedule: load target failed", assigned) {
		return
	}
	if err := rt.externalDBBackups.UpsertExternalDatabaseBackup(r.Context(), store.ExternalDatabaseBackup{
		Name: d.Name, TargetID: req.TargetID, Schedule: req.Schedule, Timezone: req.Timezone,
		Retain: req.Retain, RetainDays: req.RetainDays, Paused: req.Paused,
	}); err != nil {
		rt.internalError(w, "api: set external backup schedule failed", err, slog.String("name", d.Name))
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// handleClearExternalDatabaseBackupSchedule handles DELETE .../backup-schedule. Stored backups stay.
func (rt *Router) handleClearExternalDatabaseBackupSchedule(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.externalBackupSubject(w, r)
	if !ok {
		return
	}
	err := rt.externalDBBackups.DeleteExternalDatabaseBackup(r.Context(), d.Name)
	if err != nil && !errors.Is(err, store.ErrExternalBackupNotFound) {
		rt.internalError(w, "api: clear external backup schedule failed", err, slog.String("name", d.Name))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTriggerExternalDatabaseBackup handles POST .../backups.
func (rt *Router) handleTriggerExternalDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.externalBackupSubject(w, r)
	if !ok {
		return
	}
	var req externalBackupTrigger
	if !decodeReq(w, r, &req) {
		return
	}
	s, err := rt.externalBackupScheduleOf(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: trigger external backup: load schedule failed", err, slog.String("name", d.Name))
		return
	}
	assigned := ""
	if s != nil {
		assigned = s.TargetID
		if req.TargetID == "" {
			req.TargetID = s.TargetID
		}
	}
	if req.TargetID == "" {
		writeError(w, http.StatusBadRequest, "target_id is required")
		return
	}
	if !rt.loadBackupTarget(w, r, req.TargetID, "api: trigger external backup: load target failed", assigned) {
		return
	}
	if err := backup.CheckWorkDirSpace(); err != nil {
		rt.logger.Warn("api: trigger external backup: disk space check failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInsufficientStorage, "insufficient disk space to run a backup")
		return
	}
	id, err := backup.NewExternalRunID()
	if err != nil {
		rt.internalError(w, "api: trigger external backup: generate id failed", err)
		return
	}
	name, target := d.Name, req.TargetID
	go func() { //nolint:gosec // the run must outlive this request
		if err := rt.externalDBBackupRunner.Run(context.Background(), id, name, target); err != nil {
			rt.logger.Error("api: external backup run failed", slog.String("database", name), slog.String("id", id), slog.String("error", err.Error()))
		}
	}()
	writeJSON(w, http.StatusAccepted, externalBackupRun{ID: id, TargetID: target, Status: store.BackupStatusRunning, StartedAt: time.Now().UTC().Format(time.RFC3339)})
}

// handleTestExternalDatabaseBackup handles POST .../backups/{runId}/restore-test.
// The dump goes into a throwaway server; the source database is never written.
func (rt *Router) handleTestExternalDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.externalBackupSubject(w, r)
	if !ok {
		return
	}
	run, err := rt.externalDBBackups.GetExternalDatabaseBackupRun(r.Context(), d.Name, r.PathValue("runId"))
	if errors.Is(err, store.ErrExternalBackupNotFound) {
		writeError(w, http.StatusNotFound, "backup not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: restore test external backup: load run failed", err, slog.String("name", d.Name))
		return
	}
	if run.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, "only a successful backup can be restore tested")
		return
	}
	found := *run
	go func() { //nolint:gosec // the test must outlive this request
		if err := rt.externalDBBackupRunner.RestoreTest(context.Background(), found); err != nil {
			rt.logger.Error("api: external restore test failed", slog.String("database", found.Name), slog.String("id", found.ID), slog.String("error", err.Error()))
		}
	}()
	out := toExternalBackupRun(found)
	out.TestStatus, out.TestDetail, out.TestedAt = backup.ExternalTestRunning, "", ""
	writeJSON(w, http.StatusAccepted, out)
}
