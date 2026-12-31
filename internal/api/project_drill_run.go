package api

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	drillLowDisk       = "low_disk"
	drillBusy          = "busy"
	drillRestoreFailed = "restore_failed"
	drillUnhealthy     = "unhealthy"
	drillRunError      = "run_error"
	drillCancelled     = "cancelled"
	drillTimedOut      = "timed_out"

	drillTriggerManual   = "manual"
	drillTriggerSchedule = "schedule"

	auditActionDrillStart    = "project.drill.start"
	auditActionDrillFinish   = "project.drill.finish"
	auditActionDrillCancel   = "project.drill.cancel"
	auditActionDrillSchedule = "project.drill.schedule"
)

// errDrillCancelled marks a context a person cancelled, so it is told apart from a timeout.
var errDrillCancelled = errors.New("drill cancelled")

// projectDrillCancels holds the cancel function of the drill this process runs.
var projectDrillCancels sync.Map

// startProjectDrill saves the drill and runs its items one after another in the background.
// recheck is asked again before each item.
func (rt *Router) startProjectDrill(ctx context.Context, ds projectDrillStore, projectID, trigger, by string, plan []plannedDrillItem, recheck drillAllowed, audit *http.Request) (string, error) {
	// ref: 4e458f0d9524
	raw, err := newDebugCopyID()
	if err != nil {
		return "", err
	}
	d := store.ProjectDrill{
		ID: "drl" + strings.TrimPrefix(raw, "dbg"), ProjectID: projectID, Trigger: trigger, StartedBy: by,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	for i, p := range plan {
		it := store.ProjectDrillItem{Seq: i, Kind: p.Kind, Name: p.Name, Method: p.Method, State: store.DrillItemWaiting, BackupAt: p.backupAt()}
		if !p.provable() {
			it.State, it.ReasonCode = store.DrillItemNotProven, p.Reason
		}
		d.Items = append(d.Items, it)
	}
	// Registered before the row exists, so a cancel that sees the row always reaches this run.
	runCtx, cancel := context.WithCancelCause(context.Background())
	projectDrillCancels.Store(d.ID, cancel)
	if err := ds.CreateProjectDrill(ctx, d, rt.runtimeSettings.Int(ctx, runtimesettings.KeyProjectDrillKeep)); err != nil {
		projectDrillCancels.Delete(d.ID)
		cancel(nil)
		return "", err
	}
	rt.auditProjectDrill(ctx, audit, auditActionDrillStart, map[string]any{"project": projectID, "drill": d.ID, "trigger": trigger})
	go func() { //nolint:gosec // the request ends long before the drill does
		defer cancel(nil)
		defer projectDrillCancels.Delete(d.ID)
		rt.runProjectDrill(runCtx, ds, d, plan, recheck)
	}()
	return d.ID, nil
}

func (rt *Router) runProjectDrill(ctx context.Context, ds projectDrillStore, d store.ProjectDrill, plan []plannedDrillItem, recheck drillAllowed) {
	save := context.WithoutCancel(ctx)
	status, left := store.ProjectDrillFailed, drillRunError
	defer func() {
		// A panic here would leave the drill holding the server.
		if p := recover(); p != nil {
			rt.logger.Error("api: project drill panicked", slog.Any("panic", p), slog.String("id", d.ID))
		}
		if err := ds.FinishProjectDrill(save, d.ID, status, left, time.Now().UTC().Format(time.RFC3339)); err != nil {
			rt.logger.Error("api: project drill: finish failed", slog.String("error", err.Error()), slog.String("id", d.ID))
		}
		rt.auditProjectDrill(save, nil, auditActionDrillFinish, map[string]any{"project": d.ProjectID, "drill": d.ID, "status": status})
	}()
	proven, failed := 0, 0
	for i, p := range plan {
		if !p.provable() {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		it := d.Items[i]
		it.State = store.DrillItemRunning
		update := func() {
			if err := ds.UpdateProjectDrillItem(save, d.ID, it); err != nil {
				rt.logger.Error("api: project drill: save item failed", slog.String("error", err.Error()), slog.String("id", d.ID))
			}
		}
		update()
		rt.runDrillItem(ctx, d.StartedBy, p, recheck, &it, update)
		update()
		switch it.State {
		case store.DrillItemProven:
			proven++
		case store.DrillItemFailed:
			failed++
		}
	}
	switch {
	case errors.Is(context.Cause(ctx), errDrillCancelled):
		status, left = store.ProjectDrillCancelled, drillCancelled
	case failed == 0 && proven > 0:
		status = store.ProjectDrillPassed
	}
}

// runDrillItem runs one existing rehearsal or backup drill and records what it showed.
func (rt *Router) runDrillItem(ctx context.Context, by string, p plannedDrillItem, recheck drillAllowed, it *store.ProjectDrillItem, update func()) {
	it.State, it.ReasonCode = store.DrillItemNotProven, drillRunError
	timeout := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyProjectDrillItemTimeoutSec)) * time.Second
	ctx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	ok, err := recheck(ctx, p)
	if err != nil {
		rt.logger.Warn("api: project drill: access check failed", slog.String("error", err.Error()), slog.String("name", p.Name))
		return
	}
	if !ok {
		it.ReasonCode = drillNoAccess
		return
	}
	if p.Method == drillMethodRehearsal {
		rt.runDrillRehearsal(ctx, by, p, it, update)
	} else {
		rt.runDrillBackup(ctx, by, p, it, update)
	}
	switch {
	case it.State == store.DrillItemProven:
	case errors.Is(context.Cause(ctx), errDrillCancelled):
		it.State, it.ReasonCode = store.DrillItemNotProven, drillCancelled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		it.State, it.ReasonCode = store.DrillItemNotProven, drillTimedOut
	}
}

func (rt *Router) runDrillRehearsal(ctx context.Context, by string, p plannedDrillItem, it *store.ProjectDrillItem, update func()) {
	svc, err := rt.apps.GetDesiredService(ctx, p.App)
	if err != nil {
		it.ReasonCode = drillNothing
		return
	}
	l, ok := rt.drillRehearsalTools(ctx)
	if !ok {
		it.ReasonCode = drillUnavailable
		return
	}
	// The rehearsal reads only the request's context and writes its refusal to the response.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(p.App)+"/migration-rehearsals", nil)
	if err != nil {
		return
	}
	l.svc, l.database, l.backup, l.by = svc, p.Database, *p.Backup, by
	l.req = migrationRehearsalRequest{Source: rehearsalFromBackup, Boot: true, Database: p.Database}
	rec := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	job, release, ok := rt.prepareBootRehearsal(rec, req, l)
	if !ok {
		it.ReasonCode = drillRefusalReason(rec.status)
		rt.logger.Warn("api: project drill: rehearsal refused", slog.String("name", p.App), slog.String("reason", errorMessage(rec.body.Bytes(), rec.status)))
		return
	}
	defer release()
	it.RunID = job.row.ID
	update()
	job.run(ctx)
	it.RestoreMS, it.StartMS = drillMillis(job.restoreTook), drillMillis(job.startTook)
	switch {
	case job.row.Status == store.MigrationRehearsalPassed:
		it.State, it.ReasonCode = store.DrillItemProven, ""
	case errors.Is(context.Cause(ctx), errDrillCancelled):
		it.ReasonCode = drillCancelled
	case job.row.Status == store.MigrationRehearsalFailed:
		it.State, it.ReasonCode = store.DrillItemFailed, drillUnhealthy
	case job.row.Reason == errRehearsalRestore.reason:
		it.State, it.ReasonCode = store.DrillItemFailed, drillRestoreFailed
	case job.row.Reason == errRehearsalLowDisk.reason:
		it.ReasonCode = drillLowDisk
	}
}

func drillRefusalReason(status int) string {
	switch status {
	case http.StatusInsufficientStorage:
		return drillLowDisk
	case http.StatusTooManyRequests:
		return drillBusy
	}
	return drillUnavailable
}

func drillMillis(d time.Duration) *int64 {
	if d <= 0 {
		return nil
	}
	ms := d.Milliseconds()
	return &ms
}

func (rt *Router) runDrillBackup(ctx context.Context, by string, p plannedDrillItem, it *store.ProjectDrillItem, update func()) {
	id, err := rt.backupProtection.StartDrill(ctx, p.Backup.ID)
	if errors.Is(err, backup.ErrDrillBusy) || errors.Is(err, backup.ErrDrillCapacity) {
		it.ReasonCode = drillBusy
		return
	}
	if err != nil {
		rt.logger.Warn("api: project drill: backup drill did not start", slog.String("error", err.Error()), slog.String("name", p.Name))
		return
	}
	it.RunID = id
	update()
	tick := time.NewTicker(time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyProjectDrillPollSec)) * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if rt.runCancels != nil {
				if cerr := rt.runCancels.Cancel(store.RunKindDrill, id, by); cerr != nil && !errors.Is(cerr, backup.ErrRunNotRunning) {
					rt.logger.Warn("api: project drill: cancel backup drill failed", slog.String("error", cerr.Error()), slog.String("id", id))
				}
			}
			return
		case <-tick.C:
		}
		got, err := rt.backupProtectionStore.GetBackupDrill(ctx, id)
		// The row appears a moment after the start.
		if errors.Is(err, sql.ErrNoRows) || (err == nil && got.Status == store.DrillStatusRunning) {
			continue
		}
		if err != nil {
			if ctx.Err() == nil {
				rt.logger.Warn("api: project drill: read backup drill failed", slog.String("error", err.Error()), slog.String("id", id))
			}
			continue
		}
		switch got.Status {
		case store.DrillStatusPassed:
			it.State, it.ReasonCode, it.RestoreMS = store.DrillItemProven, "", &got.DurationMS
		case store.DrillStatusFailed:
			it.State, it.ReasonCode, it.RestoreMS = store.DrillItemFailed, drillRestoreFailed, &got.DurationMS
		case store.DrillStatusCanceled:
			it.ReasonCode = drillCancelled
		}
		return
	}
}

// RecoverProjectDrills closes drills a stopped control plane left running; their copies are
// removed by the rehearsal and backup drill recovery.
func (rt *Router) RecoverProjectDrills(ctx context.Context) {
	ds, ok := rt.databases.(projectDrillStore)
	if !ok {
		return
	}
	if err := ds.InterruptProjectDrills(ctx, time.Now().UTC().Format(time.RFC3339)); err != nil {
		rt.logger.Warn("api: project drill: recovery failed", slog.String("error", err.Error()))
	}
}

// RunProjectDrillScheduler starts due project drills until ctx ends.
func (rt *Router) RunProjectDrillScheduler(ctx context.Context) {
	ds, ok := rt.databases.(projectDrillStore)
	if !ok || rt.projects == nil || rt.runtimeSettings == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyProjectDrillTickSec)) * time.Second
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		rt.runDueProjectDrills(ctx, ds, time.Now())
	})
}

func (rt *Router) runDueProjectDrills(ctx context.Context, ds projectDrillStore, now time.Time) {
	schedules, err := ds.ListProjectDrillSchedules(ctx)
	if err != nil {
		rt.logger.Warn("api: project drill: read schedules failed", slog.String("error", err.Error()))
		return
	}
	for _, s := range schedules {
		if s.EveryHours <= 0 {
			continue
		}
		due, err := rt.drillNextDue(ctx, ds, s)
		if err != nil {
			rt.logger.Warn("api: project drill: read history failed", slog.String("error", err.Error()), slog.String("project", s.ProjectID))
			continue
		}
		if now.Before(due) {
			continue
		}
		if _, running, err := ds.RunningProjectDrill(ctx); err != nil || running {
			return
		}
		rt.runScheduledProjectDrill(ctx, ds, s, now)
	}
}

// drillNextDue counts from the newest drill or the last schedule change, whichever is later.
func (rt *Router) drillNextDue(ctx context.Context, ds projectDrillStore, s store.ProjectDrillSchedule) (time.Time, error) {
	anchor, _ := time.Parse(time.RFC3339, s.UpdatedAt)
	rows, err := ds.ListProjectDrills(ctx, s.ProjectID, 1)
	if err != nil {
		return time.Time{}, err
	}
	if len(rows) > 0 {
		if at, perr := time.Parse(time.RFC3339, rows[0].StartedAt); perr == nil && at.After(anchor) {
			anchor = at
		}
	}
	return anchor.Add(time.Duration(s.EveryHours) * time.Hour), nil
}

// runScheduledProjectDrill runs as the creator. A creator who may no longer run all of it turns the schedule off.
func (rt *Router) runScheduledProjectDrill(ctx context.Context, ds projectDrillStore, s store.ProjectDrillSchedule, now time.Time) {
	warn := func(step string, err error) {
		rt.logger.Warn("api: project drill: scheduled run failed", slog.String("step", step), slog.String("error", err.Error()), slog.String("project", s.ProjectID))
	}
	readAt := s.UpdatedAt
	note := func(msg string, off bool) {
		s.LastError, s.UpdatedAt = msg, now.UTC().Format(time.RFC3339Nano)
		if off {
			s.EveryHours = 0
		}
		if err := ds.UpdateProjectDrillSchedule(ctx, s, readAt); err != nil {
			warn("save schedule", err)
		}
	}
	actor, allowed, err := rt.principalDrillAccess(ctx, s.PrincipalType, s.PrincipalID)
	var refusal creatorRefusal
	switch {
	case errors.As(err, &refusal), errors.Is(err, store.ErrUserNotFound), errors.Is(err, store.ErrAPITokenNotFound):
		note("the schedule was turned off: its creator may no longer run it", true)
		return
	case err != nil:
		warn("load creator", err)
		return
	}
	ok, err := actor.allowed(ctx, AbilityWriteSensitive, projectRef(s.ProjectID))
	if err != nil {
		warn("check project access", err)
		return
	}
	plan, err := rt.planProjectDrill(ctx, ds, s.ProjectID)
	if err != nil {
		warn("plan", err)
		return
	}
	provable := 0
	for _, p := range plan {
		if !ok || !p.provable() {
			continue
		}
		if ok, err = allowed(ctx, p); err != nil {
			warn("check item access", err)
			return
		}
		provable++
	}
	switch {
	case !ok:
		note("the schedule was turned off: its creator may no longer run every item", true)
	case provable == 0:
		note("nothing in this project can be proven, so no drill ran", false)
	default:
		if _, err := rt.startProjectDrill(ctx, ds, s.ProjectID, drillTriggerSchedule, "schedule", plan, allowed, nil); err != nil {
			warn("start", err)
			return
		}
		if s.LastError != "" {
			s.LastError = ""
			if err := ds.UpdateProjectDrillSchedule(ctx, s, readAt); err != nil {
				warn("save schedule", err)
			}
		}
	}
}
