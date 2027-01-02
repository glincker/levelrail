package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

var _ pipeline.OpsActions = (*Router)(nil)

// authorizePipelineSteps holds the caller to what the backup trigger and one-off
// job routes require, so a pipeline never grants more than they do.
func (rt *Router) authorizePipelineSteps(w http.ResponseWriter, r *http.Request, def *pipeline.Definition, app string) bool {
	// ref: b617ed5ace52
	steps := pipeline.PrivilegedSteps(def, app)
	return rt.authorizeReleaseSteps(w, r, steps.ReleaseApps) &&
		rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusForbidden, "run-job steps require the root ability on the target app"), appRefs(steps.JobApps)...) &&
		rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusForbidden, "release steps require the write_sensitive ability on the app"), appRefs(steps.ReleaseApps)...) &&
		rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusForbidden, "backup steps require the write_sensitive ability on the database"), databaseRefs(steps.Databases)...)
}

// authorizeReleaseSteps keeps the GitHub App's write access from team scoped callers, and
// from agents, whose repository writes must stay behind the git write hold.
func (rt *Router) authorizeReleaseSteps(w http.ResponseWriter, r *http.Request, apps []string) bool {
	if len(apps) == 0 {
		return true
	}
	if !gitHubAppTokenAllowed(r.Context()) {
		writeError(w, http.StatusForbidden, msgReleaseTeamScoped)
		return false
	}
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: authorize release steps: resolve caller", err)
		return false
	}
	if rt.callerIsAgent(r) || isAgentToken(rec) {
		writeError(w, http.StatusForbidden, msgReleaseAgent)
		return false
	}
	return true
}

// isAgentToken covers registered agents and tokens that only carry an agent label.
func isAgentToken(rec *store.APIToken) bool {
	return rec != nil && (rec.AgentID != "" || rec.AgentName != "")
}

// authorizePipelineTargets applies callerBackupTarget to backup steps at save time, as runs have no caller.
func (rt *Router) authorizePipelineTargets(w http.ResponseWriter, r *http.Request, def *pipeline.Definition) bool {
	hidden, err := rt.backupTargetsHidden(r)
	if err != nil {
		rt.internalError(w, "api: pipeline backup target: resolve caller", err)
		return false
	}
	if !hidden {
		return true
	}
	for _, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			if s.Kind() != pipeline.KindBackup {
				continue
			}
			db, err := rt.databases.GetDesiredDatabase(r.Context(), s.With["database"])
			if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
				rt.internalError(w, "api: pipeline backup target: load database", err)
				return false
			}
			if db == nil || db.BackupTargetID == "" || s.With["target"] != db.BackupTargetID {
				writeError(w, http.StatusNotFound, "backup target not found")
				return false
			}
		}
	}
	return true
}

// authorizePipelineYAML is authorizePipelineSteps for stored YAML; unparsable text is refused.
func (rt *Router) authorizePipelineYAML(w http.ResponseWriter, r *http.Request, yaml, app string) bool {
	def, err := pipeline.Parse([]byte(yaml))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return rt.authorizePipelineSteps(w, r, def, app)
}

// Backup implements pipeline.OpsActions with the same runner as the manual trigger.
func (rt *Router) Backup(ctx context.Context, database, targetID, label string, log func(string)) (string, error) {
	if rt.backupRunner == nil {
		return "", errors.New("backups are not configured on this control plane (no master key set)")
	}
	db, err := rt.databases.GetDesiredDatabase(ctx, database)
	if err != nil {
		return "", fmt.Errorf("load database %q: %w", database, err)
	}
	if !store.EngineSupportsBackups(db.Engine) {
		return "", fmt.Errorf("backups are not available for %s databases", db.Engine)
	}
	if rt.diskGuard != nil {
		if err := rt.diskGuard.Refuse(diskguard.OpBackup); err != nil {
			return "", err
		}
	}
	if _, err := rt.userBackupTarget(ctx, targetID); err != nil {
		return "", fmt.Errorf("load backup target %q: %w", targetID, err)
	}
	if err := backup.CheckWorkDirSpace(); err != nil {
		return "", err
	}
	label, err = store.NormalizeBackupLabel(label)
	if err != nil {
		return "", err
	}
	id, err := randomBackupHistoryID()
	if err != nil {
		return "", err
	}
	endRun, free := backup.TryClaimBackup(database)
	if !free {
		return "", errors.New(msgBackupBusyDatabase)
	}
	started := false
	defer func() {
		if !started {
			endRun()
		}
	}()
	if ls, ok := rt.backupHistory.(backupLabelStore); ok && label != "" {
		if err := ls.SetBackupLabel(ctx, id, label); err != nil {
			return "", fmt.Errorf("save backup label: %w", err)
		}
	}
	log("backup " + id + " of " + database + " started")
	done := make(chan error, 1)
	// Detached like the API trigger: stopping the wait must not leave a half written backup row.
	started = true
	go func() {
		defer safego.RecoverThen("pipeline backup", func() {
			endRun()
			rt.failBackupRun(id)
			done <- errors.New(panicRunMessage)
		})
		err := rt.backupRunner.RunBackup(context.WithoutCancel(ctx), id, database, db.Engine, databaseContainerName(database), targetID)
		endRun()
		if err != nil {
			rt.logger.Error("api: pipeline backup failed", slog.String("error", err.Error()), slog.String("id", id), slog.String("database", database))
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			return id, err
		}
		log("backup " + id + " succeeded")
		return id, nil
	case <-ctx.Done():
		return id, fmt.Errorf("stopped waiting for backup %s, which keeps running: %w", id, ctx.Err())
	}
}

// RunJob implements pipeline.OpsActions as a single attempt one-off job. Output
// stays in the job's run history, which needs read_sensitive, not in pipeline logs.
func (rt *Router) RunJob(ctx context.Context, app string, command []string, log func(string)) error {
	oneShotInit()
	attempter, ok := rt.scheduledTaskRunner.(oneShotAttempter)
	if !ok {
		return errors.New("scheduled task execution is not configured on this control plane")
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return fmt.Errorf("load app %q: %w", app, err)
	}
	if !svc.ExecEnabled {
		return fmt.Errorf("exec is disabled for app %q", app)
	}
	spec := scheduledtask.OneShotSpec{Completions: 1, Parallelism: 1, BackoffBase: oneShotBackoff.RetryBackoff, BackoffMax: oneShotBackoff.MaxRetryBackoff}
	if err := spec.Validate(oneShotLimits); err != nil {
		return err
	}
	timeout := int(oneShotLimits.Timeout.Seconds())
	if dl, ok := ctx.Deadline(); ok {
		timeout = min(timeout, max(1, int(time.Until(dl).Seconds())))
	}
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppsRunMaxConcurrentPerApp)
	release, ok := oneShotRuns.acquire(app, limit)
	if !ok {
		return fmt.Errorf("app %q already has %d one-off runs active", app, limit)
	}
	defer release()
	jobID, err := randomOneShotID()
	if err != nil {
		return err
	}
	taskID, err := randomScheduledTaskID()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	task := store.ScheduledTask{
		ID: taskID, ServiceName: app, Command: command, Schedule: oneShotTaskSchedule, Enabled: false,
		Name: oneShotTaskNamePrefix + jobID, Mode: store.ScheduledTaskModeFresh, TimeoutSeconds: rt.clampOneShotTimeout(ctx, timeout),
		Source: store.ScheduledTaskSourceAPI, CreatedAt: now, UpdatedAt: now,
	}
	rt.applyOneShotResourceLimits(ctx, &task)
	if err := rt.scheduledTasks.SaveScheduledTask(ctx, task); err != nil {
		return fmt.Errorf("save job: %w", err)
	}
	entry := &scheduledtask.OneShotEntry{ID: jobID, App: app, TaskID: taskID, Spec: spec, Job: &scheduledtask.OneShot{}}
	entry.Job.Init(spec)
	bg := context.WithoutCancel(ctx)
	if p := rt.oneShotPersister(ctx); p != nil {
		if err := p.SaveOneShotJob(bg, storedOneShotJob(entry, entry.Job.Snapshot())); err != nil {
			_ = rt.scheduledTasks.DeleteScheduledTask(bg, taskID)
			return fmt.Errorf("persist job: %w", err)
		}
		entry.Job.OnUpdate = func(s scheduledtask.OneShotSnapshot) {
			if err := p.SaveOneShotJob(bg, storedOneShotJob(entry, s)); err != nil {
				rt.logger.Error("api: persist one-shot job failed", slog.String("error", err.Error()), slog.String("job", jobID))
			}
		}
		rt.pruneOneShotJobs(bg, p)
	}
	oneShotRegistry.Add(entry)
	runCtx, cancel := context.WithCancelCause(ctx)
	oneShotRuns.track(jobID, func() { cancel(scheduledtask.ErrRunCancelled) })
	defer func() {
		oneShotRuns.untrack(jobID)
		cancel(nil)
	}()
	log("job " + jobID + " started on " + app)
	var attemptErr error
	entry.Job.Run(runCtx, spec, func(ctx context.Context, _, _ int) scheduledtask.AttemptOutcome {
		out, err := attempter.RunAttempt(ctx, task)
		if err != nil {
			attemptErr = err
			if out.Status == "" {
				out.Status = store.ScheduledTaskStatusFailed
			}
		}
		return out
	})
	s := entry.Job.Snapshot()
	if s.Succeeded < s.Completions {
		if attemptErr != nil {
			return fmt.Errorf("job %s: %w", jobID, attemptErr)
		}
		return fmt.Errorf("job %s did not succeed (%s), see its run history", jobID, s.State)
	}
	log("job " + jobID + " succeeded")
	return nil
}
