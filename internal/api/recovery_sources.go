package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/mailbackup"
	"github.com/glincker/levelrail/internal/store"
)

// recoveryBackupScan bounds the attempts read per request, successes included.
const recoveryBackupScan = 2000

// recoveryJobStatuses are the stored statuses that are errors. Skips and replacements were decisions.
var recoveryJobStatuses = []string{
	store.ScheduledTaskStatusFailed, store.ScheduledTaskStatusTimeout, store.ScheduledTaskStatusInterrupted,
	store.ScheduledTaskStatusMissed, store.ScheduledTaskStatusContainerNotRunning,
}

// recoveryBackupState is what the attempts newer than the listed failure say about one database or volume.
type recoveryBackupState struct {
	index                       int
	running, succeeded, failure bool
}

// recoveryBackupRow is one attempt. composeService is set for a compose database, whose app is in ServiceName.
type recoveryBackupRow struct {
	store.BackupHistory
	composeService string
}

func (rt *Router) recoveryBackups(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	// ref: 6b9c85e9a75c
	rd, err := recoveryReaderOf(rt.backupHistory)
	if err != nil {
		return nil, false, err
	}
	apps, databases, err := rd.BackupOwnersSince(ctx, s.since)
	if err != nil {
		return nil, false, err
	}
	databases = visibleRecoveryNames(databases, "", s.canDB)
	if s.app != "" {
		databases = nil
	}
	history, err := rd.ListBackupHistorySince(ctx, visibleRecoveryNames(apps, s.app, s.canApp), databases, s.since, recoveryBackupScan)
	if err != nil {
		return nil, false, err
	}
	compose, composeCut, err := rt.recoveryComposeRuns(ctx, s)
	if err != nil {
		return nil, false, err
	}
	rows := make([]recoveryBackupRow, 0, len(history)+len(compose))
	for _, h := range history {
		rows = append(rows, recoveryBackupRow{BackupHistory: h})
	}
	rows = append(rows, compose...)
	cutoff := time.Now().Add(-backup.StaleRunningFromEnv(os.LookupEnv))
	dbs := map[string]*store.DesiredDatabase{}
	states := map[string]*recoveryBackupState{}
	var items []recoveryItem
	for _, h := range rows {
		started, err := time.Parse(time.RFC3339, h.StartedAt)
		if err != nil {
			return nil, false, fmt.Errorf("backup %q: %w", h.ID, err)
		}
		if h.DatabaseName != "" {
			db, err := rt.recoveryDatabase(ctx, dbs, h.DatabaseName)
			if err != nil {
				return nil, false, err
			}
			// A dump of a deleted database that had the same name says nothing about this one.
			if db != nil && !db.OwnsBackup(h.InstanceID, h.StartedAt) {
				continue
			}
		}
		key := recoveryBackupKey(h.DatabaseName, h.ServiceName, h.VolumeName, h.composeService)
		st := states[key]
		if st == nil {
			st = &recoveryBackupState{index: -1}
			states[key] = st
		}
		at, status := started, recoveryStatusInterrupted
		switch {
		case h.Status == store.BackupStatusSucceeded:
			st.succeeded = st.succeeded || st.index < 0
			continue
		case h.Status == store.BackupStatusRunning && started.After(cutoff):
			st.running = st.running || st.index < 0
			continue
		case h.Status == store.BackupStatusFailed:
			status = h.Status
			if fin, err := time.Parse(time.RFC3339, h.FinishedAt); err == nil {
				at = fin
			}
		}
		if !s.has(at) {
			st.failure = st.failure || (st.index < 0 && !at.Before(s.until))
			continue
		}
		if st.index >= 0 {
			items[st.index].Failures++
			continue
		}
		st.index = len(items)
		it := recoveryItem{Kind: recoveryKindBackup, ID: h.ID, App: h.ServiceName, Database: h.DatabaseName, Volume: h.VolumeName, Service: h.composeService, TargetID: h.TargetID,
			Name: h.DatabaseName, Status: status, FailedAt: at.UTC(), Failures: 1, SideEffects: []string{},
			Failure: recoveryFailure(h.Error, "the server stopped while this backup was running")}
		if h.composeService != "" {
			it.Name, it.ProjectID = h.ServiceName+"/"+h.composeService, s.services[h.ServiceName+"-"+h.composeService].ProjectID
		} else if h.DatabaseName == "" {
			it.Name, it.ProjectID = h.ServiceName+"/"+h.VolumeName, s.services[h.ServiceName].ProjectID
		} else if db := dbs[h.DatabaseName]; db != nil {
			it.ProjectID = db.ProjectID
		}
		items = append(items, it)
	}
	items, cut := newestRecoveryItems(items)
	for i := range items {
		it := &items[i]
		if err := rt.recoveryBackupAnswer(ctx, s, it, dbs[it.Database], *states[recoveryBackupKey(it.Database, it.App, it.Volume, it.Service)]); err != nil {
			return nil, false, err
		}
	}
	return items, cut || composeCut || len(history) >= recoveryBackupScan, nil
}

func recoveryBackupKey(database, app, volume, composeService string) string {
	return database + "\x00" + app + "\x00" + volume + "\x00" + composeService
}

// recoveryComposeRuns reads the attempts of every compose database service of the apps the caller may see,
// newest first per service.
func (rt *Router) recoveryComposeRuns(ctx context.Context, s *recoveryScope) ([]recoveryBackupRow, bool, error) {
	if rt.composeDBBackups == nil || rt.appGroups == nil {
		return nil, false, nil
	}
	var apps []string
	for name, svc := range s.services {
		if _, ok := backup.ComposeServiceEngine(svc.Image); ok && svc.AppID != "" && svc.AppID != name {
			apps = append(apps, svc.AppID)
		}
	}
	slices.Sort(apps)
	var out []recoveryBackupRow
	more := false
	for _, app := range visibleRecoveryNames(slices.Compact(apps), s.app, s.canApp) {
		members, err := rt.appGroups.ListServicesByApp(ctx, app)
		if err != nil {
			return nil, false, fmt.Errorf("list services of %q: %w", app, err)
		}
		for _, m := range members {
			if _, ok := backup.ComposeServiceEngine(m.Image); !ok {
				continue
			}
			service := strings.TrimPrefix(m.Name, app+"-")
			runs, err := rt.composeDBBackups.ListComposeServiceBackupRuns(ctx, app, service, recoveryScanMax)
			if err != nil {
				return nil, false, fmt.Errorf("list backups of %q/%q: %w", app, service, err)
			}
			for i, run := range runs {
				started, err := time.Parse(time.RFC3339, run.StartedAt)
				if err != nil {
					return nil, false, fmt.Errorf("backup %q: %w", run.ID, err)
				}
				if started.Before(s.since) {
					break
				}
				more = more || i == recoveryScanMax-1
				out = append(out, recoveryBackupRow{composeService: service, BackupHistory: store.BackupHistory{ID: run.ID, ServiceName: app,
					TargetID: run.TargetID, Status: run.Status, Error: run.Error, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt}})
			}
		}
	}
	return out, more, nil
}

func (rt *Router) recoveryDatabase(ctx context.Context, seen map[string]*store.DesiredDatabase, name string) (*store.DesiredDatabase, error) {
	if db, ok := seen[name]; ok {
		return db, nil
	}
	db, err := rt.databases.GetDesiredDatabase(ctx, name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		seen[name] = nil
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load database %q: %w", name, err)
	}
	seen[name] = db
	return db, nil
}

func (rt *Router) recoveryBackupAnswer(ctx context.Context, s *recoveryScope, it *recoveryItem, db *store.DesiredDatabase, st recoveryBackupState) error {
	switch {
	case st.running:
		it.block(recoveryRunning, "a backup of it is running now")
	case st.succeeded:
		it.block(recoverySucceededSince, "a later backup succeeded")
	case st.failure:
		it.block(recoveryNewerFailure, "a later backup failed after this window, look at that one")
	case backup.IsExternalOwner(it.App):
		it.block(recoveryUnavailable, "this app is not managed here, start its backup from the external app")
	case it.Database != "" && db == nil:
		it.block(recoveryGone, "the database no longer exists")
	case it.Database != "" && db.Suspended:
		it.block(recoveryDisabled, "the database is stopped, start it first")
	case it.Service != "" && s.services[it.App+"-"+it.Service].Suspended:
		it.block(recoveryDisabled, "the database service is stopped, start it first")
	}
	if it.Blocked != "" {
		return nil
	}
	ref, runner, assigned := databaseRef(it.Database), rt.backupRunner != nil, ""
	switch {
	case it.Database != "":
		assigned = db.BackupTargetID
	case it.Service != "":
		ref, runner = appRef(it.App), rt.composeDBBackupRunner != nil
		assigned = rt.composeBackupTargetID(ctx, it.App, it.Service)
	default:
		cw := &rerunCaptureWriter{header: http.Header{}}
		if _, ok := rt.loadServiceVolume(cw, s.r, it.App, it.Volume, "api: recovery: load volume"); !ok {
			return recoveryRefusal(it, cw)
		}
		ref, runner = appRef(it.App), rt.serviceVolumeBackupRunner != nil
		var err error
		if assigned, err = rt.volumeBackupTargetID(ctx, it.App, it.Volume); err != nil {
			return err
		}
	}
	if !runner {
		it.block(recoveryUnavailable, "backups are not configured on this server")
		return nil
	}
	it.CanRerun = true
	if err := s.permit(ctx, it, AbilityWriteSensitive, ref); err != nil || !it.CanRerun {
		return err
	}
	_, err := rt.callerBackupTarget(s.r, it.TargetID, assigned)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		it.block(recoveryUnavailable, "the storage destination of this backup is not available to you, start a backup to another one")
		return nil
	}
	return err
}

// The ids of the two control plane backups. The web picks the rerun route by them.
const (
	recoveryCPLocal  = "local"
	recoveryCPOffbox = "offbox"
)

// cpLocalBackupStatus is swapped in tests.
var cpLocalBackupStatus = cpbackup.LocalBackupStatus

// recoveryControlPlane lists the last failed control plane backups. Only the last outcome of each is kept.
func (rt *Router) recoveryControlPlane(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	var items []recoveryItem
	add := func(id, name string, at time.Time, failure string) *recoveryItem {
		items = append(items, recoveryItem{Kind: recoveryKindControlPlane, ID: id, Name: name, Status: store.BackupStatusFailed,
			FailedAt: at.UTC(), Failure: recoveryFailure(failure, "the backup failed"), Failures: 1, CanRerun: true, SideEffects: []string{}})
		return &items[len(items)-1]
	}
	if st := cpLocalBackupStatus(); rt.cpBackups != nil && !st.LastErrorAt.IsZero() && s.has(st.LastErrorAt) {
		it := add(recoveryCPLocal, "local snapshot", st.LastErrorAt, st.LastError)
		if st.LastOKAt.After(st.LastErrorAt) {
			it.block(recoverySucceededSince, "a later backup succeeded")
		}
	}
	if rt.cpDR != nil {
		st, err := rt.cpDR.Status(ctx)
		if err != nil {
			return nil, false, fmt.Errorf("control plane off-box status: %w", err)
		}
		if st.LastBackupError != "" && st.LastAttemptAt != nil && s.has(*st.LastAttemptAt) {
			it := add(recoveryCPOffbox, "off-box backup", *st.LastAttemptAt, st.LastBackupError)
			switch {
			case st.BackupRunning:
				it.block(recoveryRunning, "a backup is running now")
			case !st.Enabled:
				it.block(recoveryDisabled, "off-box backups are switched off")
			}
		}
	}
	items, more := newestRecoveryItems(items)
	return items, more, nil
}

// recoveryMail lists the mail apps whose last backup failed, scheduled or started by hand.
func (rt *Router) recoveryMail(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	cfg := rt.mail.backup
	var items []recoveryItem
	for name, svc := range s.services {
		if (s.app != "" && s.app != name) || !rt.isInstanceMailApp(ctx, svc) {
			continue
		}
		it, found, err := rt.recoveryMailItem(ctx, s, cfg, svc)
		if err != nil {
			return nil, false, err
		}
		if found {
			items = append(items, it)
		}
	}
	items, more := newestRecoveryItems(items)
	return items, more, nil
}

func (rt *Router) recoveryMailItem(ctx context.Context, s *recoveryScope, cfg *mailBackupConfig, svc store.DesiredService) (recoveryItem, bool, error) {
	it := recoveryItem{Kind: recoveryKindMail, ID: svc.Name, App: svc.Name, ProjectID: svc.ProjectID, Name: svc.Name,
		Failures: 1, CanRerun: true, SideEffects: []string{}}
	job := cfg.current(svc.Name)
	running := job != nil && job.State == mailJobRunning
	found := func(at time.Time, status, failure string) {
		if s.has(at) && at.After(it.FailedAt) {
			it.FailedAt, it.Status, it.Failure = at.UTC(), status, recoveryFailure(failure, "the backup failed")
		}
	}
	if st, ok := rt.mailScheduleStore(); ok {
		sched, saved, err := st.GetMailBackupSchedule(ctx, svc.Name)
		if err != nil {
			return it, false, fmt.Errorf("mail backup schedule of %q: %w", svc.Name, err)
		}
		if saved && sched.LastRunAt != "" {
			at, err := time.Parse(time.RFC3339Nano, sched.LastRunAt)
			if err != nil {
				return it, false, fmt.Errorf("mail backup schedule of %q: %w", svc.Name, err)
			}
			switch {
			case sched.LastStatus == store.MailBackupRunFailed:
				found(at, store.BackupStatusFailed, sched.LastError)
			case sched.LastStatus == store.MailBackupRunRunning && !running:
				found(at, recoveryStatusInterrupted, "the server stopped while this backup was running")
			}
		}
	}
	if job != nil && job.Kind == "backup" && job.State == mailJobFailed && job.FinishedAt != nil {
		found(*job.FinishedAt, store.BackupStatusFailed, job.Error)
	}
	if it.FailedAt.IsZero() {
		return it, false, nil
	}
	sink, err := cfg.sink(svc.Name)
	if err != nil {
		return it, false, err
	}
	backups, err := mailbackup.List(ctx, sink)
	if err != nil {
		return it, false, fmt.Errorf("list mail backups of %q: %w", svc.Name, err)
	}
	switch {
	case running:
		it.block(recoveryRunning, "a backup or restore of it is running now")
	case slices.ContainsFunc(backups, func(m mailbackup.Manifest) bool { return m.Verified && m.CreatedAt.After(it.FailedAt) }):
		it.block(recoverySucceededSince, "a later backup succeeded")
	case strings.HasPrefix(svc.MaintenanceHold, mailRestoreHoldPrefix):
		it.block(recoveryUnavailable, "a mail restore holds this app")
	case len(cfg.recipients) == 0:
		it.block(recoveryUnavailable, "the instance backup encryption key is off")
	}
	return it, true, nil
}

type recoveryJobHit struct {
	item recoveryItem
	task store.ScheduledTask
	// started is compared with the last run, which is stored by its start.
	started time.Time
}

func (rt *Router) recoveryJobs(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	var names []string
	for name := range s.services {
		if s.canApp(name) && (s.app == "" || s.app == name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	tasks, err := rt.tasksForServices(ctx, names)
	if err != nil {
		return nil, false, fmt.Errorf("list jobs: %w", err)
	}
	hits := map[string]*recoveryJobHit{}
	more := false
	for _, name := range names {
		jobs := map[string]store.ScheduledTask{}
		for _, t := range tasks[name] {
			if !isOneShotTask(t) {
				jobs[t.ID] = t
			}
		}
		if len(jobs) == 0 {
			continue
		}
		for _, status := range recoveryJobStatuses {
			runs, err := rt.scheduledTasks.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{ServiceName: name, Status: status, Limit: recoveryScanMax})
			if err != nil {
				return nil, false, fmt.Errorf("list job runs of %q: %w", name, err)
			}
			if len(runs) >= recoveryScanMax && !runs[len(runs)-1].StartedAt.Before(s.since) {
				more = true
			}
			for _, run := range runs {
				if t, ok := jobs[run.TaskID]; ok {
					recoveryAddJobRun(s, hits, t, run)
				}
			}
		}
		// The job keeps its last result after its history was pruned.
		for id, t := range jobs {
			if hits[id] == nil && t.LastRunAt != nil && slices.Contains(recoveryJobStatuses, t.LastRunStatus) {
				recoveryAddJobRun(s, hits, t, store.ScheduledTaskRun{Status: t.LastRunStatus, StartedAt: *t.LastRunAt})
			}
		}
	}
	items := make([]recoveryItem, 0, len(hits))
	for _, h := range hits {
		items = append(items, h.item)
	}
	items, cut := newestRecoveryItems(items)
	for i := range items {
		if err := rt.recoveryJobAnswer(ctx, s, &items[i], hits[items[i].ID]); err != nil {
			return nil, false, err
		}
	}
	return items, more || cut, nil
}

func recoveryAddJobRun(s *recoveryScope, hits map[string]*recoveryJobHit, t store.ScheduledTask, run store.ScheduledTaskRun) {
	at := run.StartedAt
	if run.FinishedAt != nil {
		at = *run.FinishedAt
	}
	if !s.has(at) {
		return
	}
	failures := 1
	if h := hits[t.ID]; h != nil {
		h.item.Failures++
		if !run.StartedAt.After(h.started) {
			return
		}
		failures = h.item.Failures
	}
	ended := "the run ended as " + run.Status
	if run.ExitCode != nil {
		ended += " with exit code " + strconv.Itoa(*run.ExitCode)
	}
	hits[t.ID] = &recoveryJobHit{task: t, started: run.StartedAt, item: recoveryItem{
		Kind: recoveryKindJob, ID: t.ID, RunID: run.ID, App: t.ServiceName, ProjectID: s.services[t.ServiceName].ProjectID,
		Name: cmp.Or(t.Name, t.ID), Status: run.Status, FailedAt: at.UTC(), Failure: recoveryFailure(run.Message, ended),
		Failures: failures, SideEffects: []string{recoveryRunsCommand},
	}}
}

func (rt *Router) recoveryJobAnswer(ctx context.Context, s *recoveryScope, it *recoveryItem, h *recoveryJobHit) error {
	job := rt.jobResource(ctx, h.task)
	if job.HTTP != nil {
		it.SideEffects = []string{recoverySendsCall}
	}
	succeeded, err := rt.recoveryJobSucceeded(ctx, h)
	if err != nil {
		return err
	}
	switch {
	case job.RunningSince != nil:
		it.block(recoveryRunning, "the job is running now")
	case succeeded:
		it.block(recoverySucceededSince, "a later run succeeded")
	case !job.Enabled:
		it.block(recoveryDisabled, "the job is switched off")
	case job.AfterJob != "":
		it.block(recoveryChained, "it runs after another job, rerun that one")
	case !s.services[it.App].ExecEnabled:
		it.block(recoveryDisabled, "running commands is switched off for this app")
	case rt.scheduledTaskRunner == nil:
		it.block(recoveryUnavailable, "jobs cannot be started on this server")
	default:
		it.CanRerun = true
		return s.permit(ctx, it, AbilityRoot, appRef(it.App))
	}
	return nil
}

// recoveryJobSucceeded looks for a success after the failure. The job's last result alone is not enough: a
// skipped run overwrites it. It still counts, because old history is pruned.
func (rt *Router) recoveryJobSucceeded(ctx context.Context, h *recoveryJobHit) (bool, error) {
	if t := h.task; t.LastRunAt != nil && t.LastRunAt.After(h.started) && t.LastRunStatus == store.ScheduledTaskStatusSuccess {
		return true, nil
	}
	runs, err := rt.scheduledTasks.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{
		ServiceName: h.task.ServiceName, TaskID: h.task.ID, Status: store.ScheduledTaskStatusSuccess, Limit: 1})
	if err != nil {
		return false, fmt.Errorf("last success of job %q: %w", h.task.ID, err)
	}
	return len(runs) > 0 && runs[0].StartedAt.After(h.started), nil
}

func (rt *Router) recoveryFunctions(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	rd, err := recoveryReaderOf(rt.functionTriggers)
	if err != nil {
		return nil, false, err
	}
	names, err := rd.DeadInvocationFunctions(ctx, s.since, s.until)
	if err != nil {
		return nil, false, err
	}
	rows, err := rd.ListDeadFunctionInvocations(ctx, visibleRecoveryNames(names, s.app, s.canApp), s.since, s.until, recoveryItemsMax+1)
	if err != nil {
		return nil, false, err
	}
	canRetry := rt.callerHasAbility(s.r, AbilityDeploy)
	var items []recoveryItem
	for _, inv := range rows {
		svc, exists := s.services[inv.Function]
		answered := "the call failed"
		if inv.LastStatusCode > 0 {
			answered = "the function answered HTTP " + strconv.Itoa(inv.LastStatusCode)
		}
		it := recoveryItem{Kind: recoveryKindFunction, ID: inv.ID, App: inv.Function, ProjectID: svc.ProjectID, Name: inv.Function, Status: inv.Status,
			FailedAt: inv.UpdatedAt.UTC(), Failure: recoveryFailure(inv.LastError, answered), Failures: 1, CanRerun: true, SideEffects: []string{recoverySendsCall}}
		switch {
		case !exists:
			it.block(recoveryGone, "the function no longer exists")
		case !canRetry:
			it.block(recoveryNoPermission, "your access does not allow this rerun, it needs "+AbilityDeploy)
		}
		items = append(items, it)
	}
	items, more := newestRecoveryItems(items)
	return items, more, nil
}

func (rt *Router) recoveryWebhooks(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	hooks, err := rt.eventWebhooks.List(ctx)
	if err != nil {
		return nil, false, err
	}
	byID := make(map[string]store.EventWebhook, len(hooks))
	for _, hook := range hooks {
		byID[hook.ID] = hook
	}
	rd, err := recoveryReaderOf(rt.apps)
	if err != nil {
		return nil, false, err
	}
	rows, err := rd.ListDeadEventDeliveries(ctx, s.since, s.until, recoveryItemsMax+1)
	if err != nil {
		return nil, false, err
	}
	var items []recoveryItem
	for _, d := range rows {
		at, err := time.Parse(time.RFC3339, d.UpdatedAt)
		if err != nil {
			return nil, false, fmt.Errorf("delivery %q: %w", d.ID, err)
		}
		hook, exists := byID[d.WebhookID]
		it := recoveryItem{Kind: recoveryKindWebhook, ID: d.ID, Name: cmp.Or(hook.Name, d.WebhookID) + ": " + d.EventType, Status: d.State, FailedAt: at.UTC(),
			Failure: recoveryFailure(d.LastError, "the delivery failed"), Failures: 1, CanRerun: true, SideEffects: []string{recoverySendsCall}}
		switch {
		case !exists:
			it.block(recoveryGone, "the webhook no longer exists")
		case !hook.Enabled:
			it.block(recoveryDisabled, "the webhook is switched off")
		}
		items = append(items, it)
	}
	items, more := newestRecoveryItems(items)
	return items, more, nil
}

func (rt *Router) recoveryPipelines(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	rd, err := recoveryReaderOf(rt.pipelineStore)
	if err != nil {
		return nil, false, err
	}
	visible, err := rt.hubQueueAccess(s.r)
	if err != nil {
		return nil, false, err
	}
	apps, err := rd.FailedPipelineApps(ctx, s.since, s.until)
	if err != nil {
		return nil, false, err
	}
	rows, err := rd.ListFailedPipelineRuns(ctx, visibleRecoveryNames(apps, s.app, visible.canSee), s.since, s.until, recoveryItemsMax+1)
	if err != nil {
		return nil, false, err
	}
	rowOf := make(map[string]store.FailedPipelineRun, len(rows))
	var items []recoveryItem
	for _, row := range rows {
		rowOf[row.ID] = row
		name := cmp.Or(row.PipelineName, "pipeline") + " #" + strconv.Itoa(row.Number)
		if row.Ref != "" {
			name += " (" + strings.TrimPrefix(row.Ref, "refs/heads/") + ")"
		}
		items = append(items, recoveryItem{Kind: recoveryKindPipeline, ID: row.ID, App: row.AppName, ProjectID: visible.project(row.AppName), Name: name,
			Status: store.PipelineStatusFailed, FailedAt: row.FailedAt.UTC(), Failure: recoveryFailure(row.Reason, "the run failed"),
			Failures: row.Failures, SideEffects: []string{recoveryRunsCommand}})
	}
	items, more := newestRecoveryItems(items)
	pipes := map[string][]store.Pipeline{}
	effects := map[string]pipelineRerunEffects{}
	for i := range items {
		app := items[i].App
		if _, ok := pipes[app]; !ok {
			if pipes[app], err = rt.pipelineStore.ListPipelines(ctx, app); err != nil {
				return nil, false, fmt.Errorf("list pipelines of %q: %w", app, err)
			}
		}
		if err := rt.recoveryPipelineAnswer(ctx, s, rd, &items[i], rowOf[items[i].ID], pipes[app], visible.canSee, effects); err != nil {
			return nil, false, err
		}
	}
	return items, more, nil
}

func (rt *Router) recoveryPipelineAnswer(ctx context.Context, s *recoveryScope, rd recoveryReader, it *recoveryItem, row store.FailedPipelineRun, pipes []store.Pipeline, canSee func(string) bool, effects map[string]pipelineRerunEffects) error {
	run, err := rt.pipelineStore.GetPipelineRun(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("load run %q: %w", row.ID, err)
	}
	i := slices.IndexFunc(pipes, func(p store.Pipeline) bool { return p.ID == row.PipelineID })
	if i < 0 {
		it.block(recoveryGone, "the pipeline no longer exists")
		return nil
	}
	later, err := rd.LaterPipelineRunStatus(ctx, row.PipelineID, row.Ref, row.Number)
	if err != nil {
		return err
	}
	switch later {
	case "":
	case store.PipelineStatusSucceeded:
		it.block(recoverySucceededSince, "a later run on the same branch succeeded")
		return nil
	case store.PipelineStatusFailed:
		it.block(recoveryNewerFailure, "a later run on the same branch failed too, look at that one")
		return nil
	default:
		it.block(recoveryRunning, "a later run on the same branch is not finished")
		return nil
	}
	switch {
	case !pipes[i].Enabled:
		it.block(recoveryDisabled, "the pipeline is switched off")
		return nil
	case rt.pipelineRunner == nil:
		it.block(recoveryUnavailable, "pipeline runs cannot be started on this server")
		return nil
	}
	it.CanRerun = true
	if err := s.permit(ctx, it, AbilityDeploy, appRef(it.App)); err != nil || !it.CanRerun {
		return err
	}
	cw := &rerunCaptureWriter{header: http.Header{}}
	if !rt.authorizePipelineYAML(cw, s.r, run.Definition, run.AppName) {
		err := recoveryRefusal(it, cw)
		// The check answers 404 for a step target the caller may not use, the run itself still exists.
		if it.Blocked == recoveryGone {
			it.block(recoveryNoPermission, "one of its steps uses something you cannot: "+it.BlockedText)
		}
		return err
	}
	eff, err := rt.recoveryPipelineEffects(ctx, run, canSee, effects)
	if err != nil {
		return err
	}
	recoveryPipelinePick(it, eff)
	return nil
}

// recoveryPipelineEffects reads what a rerun can change. Runs of one definition that deploy nothing share
// the answer, only the deploy history check depends on the run.
func (rt *Router) recoveryPipelineEffects(ctx context.Context, run store.PipelineRun, canSee func(string) bool, seen map[string]pipelineRerunEffects) (pipelineRerunEffects, error) {
	key := run.PipelineID + "\x00" + run.Definition
	if eff, ok := seen[key]; ok {
		return eff, nil
	}
	jobs, err := rt.pipelineStore.ListPipelineJobs(ctx, run.ID)
	if err != nil {
		return pipelineRerunEffects{}, fmt.Errorf("list jobs of run %q: %w", run.ID, err)
	}
	eff := rt.rerunEffects(ctx, run, jobs, canSee)
	if eff.Known && len(eff.Targets) == 0 {
		seen[key] = eff
	}
	return eff, nil
}

// recoveryPipelinePick keeps a run out of a plain "rerun all" unless it is known to deploy nothing and to
// start no other pipeline: a rerun works at the old commit and can replace a newer deployment.
func recoveryPipelinePick(it *recoveryItem, eff pipelineRerunEffects) {
	it.Rerun = &eff
	var why []string
	add := func(reason, text string) {
		it.PickReasons = append(it.PickReasons, reason)
		why = append(why, text)
	}
	if !eff.Known {
		add(recoveryUnknown, "not everything it can change could be read")
	}
	if len(eff.Targets) > 0 || eff.HiddenTargets > 0 {
		it.SideEffects = append(it.SideEffects, recoveryDeploys)
		to := slices.Clone(eff.Targets)
		if eff.HiddenTargets > 0 {
			to = append(to, strconv.Itoa(eff.HiddenTargets)+" app(s) you cannot see")
		}
		add(recoveryDeploys, "it can deploy an old commit to "+strings.Join(to, ", "))
	}
	if len(eff.Starts) > 0 {
		it.SideEffects = append(it.SideEffects, recoveryStartsPipelines)
		add(recoveryStartsPipelines, "it can start "+strings.Join(eff.Starts, ", "))
	}
	if eff.NewerDeployment {
		add(recoveryNewerDeployment, "a target was deployed since")
	}
	it.NeedsPick, it.PickText = len(why) > 0, strings.Join(why, "; ")
}
