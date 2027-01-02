package deploywatch

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// SmokeRunner asks an app its smoke checks. *deploysmoke.Runner satisfies it.
type SmokeRunner interface {
	Run(ctx context.Context, svc store.DesiredService, checks []store.SmokeCheck, timeout time.Duration, containerID string) deploysmoke.Report
}

// smokeStreak counts equal outcomes in a row for one deploy. In memory: a
// restart starts the count again, which can only delay a verdict.
type smokeStreak struct {
	status string
	n      int
}

type smokeJob struct {
	svc      *store.DesiredService
	attempt  *store.DeployAttempt
	checks   []store.SmokeCheck
	attempts int
	timeout  time.Duration
	// containerID took traffic at the cutover, empty when it is not known.
	containerID string
	report      deploysmoke.Report
}

// smokeTick checks every release that took traffic and has no verdict yet.
// Apps are asked side by side; verdicts are applied one at a time.
func (w *Watcher) smokeTick(ctx context.Context, latest map[string]string) {
	if w.Smoke == nil {
		return
	}
	if w.smokeStreaks == nil {
		w.smokeStreaks = map[string]smokeStreak{}
	}
	var jobs []*smokeJob
	due := map[string]bool{}
	for service, attemptID := range latest {
		job, err := w.smokeDue(ctx, service, attemptID)
		if err != nil {
			w.logger().Error("deploywatch: smoke checks failed", slog.String("service", service), slog.String("attempt_id", attemptID), slog.String("error", err.Error()))
			due[attemptID] = true
			continue
		}
		if job != nil {
			jobs = append(jobs, job)
			due[attemptID] = true
		}
	}
	for id := range w.smokeStreaks {
		if !due[id] {
			delete(w.smokeStreaks, id)
		}
	}
	var g errgroup.Group
	g.SetLimit(max(1, w.Defaults.SmokeParallel))
	for _, job := range jobs {
		g.Go(func() error {
			if job.containerID == "" {
				job.report = deploysmoke.Report{Status: store.SmokeSkipped, Message: "the container that took traffic is not known"}
				return nil
			}
			job.report = w.Smoke.Run(ctx, *job.svc, job.checks, job.timeout, job.containerID)
			return nil
		})
	}
	_ = g.Wait()
	if ctx.Err() != nil {
		return
	}
	for _, job := range jobs {
		w.judgeSmoke(ctx, job)
	}
}

// smokeWanted loads what applies to a release now. ok is false when it must
// not be judged: checks are off, they were changed after it took traffic, or
// an operator stopped its watch.
func (w *Watcher) smokeWanted(ctx context.Context, service, attemptID string) (settings store.DeploySmokeSettings, containerID string, ok bool, err error) {
	settings, err = w.Store.GetDeploySmokeSettings(ctx, service)
	if err != nil || !settings.Enabled || len(settings.Checks) == 0 {
		return settings, "", false, err
	}
	events, err := w.Store.ListGateEvents(ctx, attemptID)
	if err != nil {
		return settings, "", false, err
	}
	st := readWatchState(events)
	ok = !st.cutoverAt.IsZero() && settings.UpdatedAt.Before(st.cutoverAt) && !deploysafety.WatchStopped(events)
	return settings, st.containerID, ok, nil
}

// smokeDue returns the work for a release that should be asked now, nil when
// it has a verdict already or when asking could blame the wrong release.
func (w *Watcher) smokeDue(ctx context.Context, service, attemptID string) (*smokeJob, error) {
	settings, containerID, ok, err := w.smokeWanted(ctx, service, attemptID)
	if err != nil || !ok {
		return nil, err
	}
	runs, err := w.Store.ListSmokeRuns(ctx, attemptID)
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		if r.Trigger == store.SmokeTriggerAuto {
			return nil, nil
		}
	}
	svc, attempt, err := w.liveRelease(ctx, service, attemptID)
	if err != nil || svc == nil {
		return nil, err
	}
	job := &smokeJob{svc: svc, attempt: attempt, checks: settings.Checks, containerID: containerID}
	job.attempts, job.timeout = deploysafety.ResolveSmoke(w.Defaults, settings)
	return job, nil
}

// liveRelease returns the app and attempt while attemptID is what the app
// should be running, nil once it failed, sleeps or another deploy took over.
func (w *Watcher) liveRelease(ctx context.Context, service, attemptID string) (*store.DesiredService, *store.DeployAttempt, error) {
	svc, err := w.Store.GetDesiredService(ctx, service)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if svc.Suspended || svc.RunsToCompletion() {
		return nil, nil, nil
	}
	sleep, err := w.Store.GetAppSleep(ctx, service)
	if err != nil || sleep.Sleeping {
		return nil, nil, err
	}
	attempts, err := store.AttemptHistory(ctx, w.Store, service)
	if err != nil {
		return nil, nil, err
	}
	// Newest first: a deploy that is running may already be replacing the container.
	for i := range attempts {
		a := &attempts[i]
		if a.ID == attemptID {
			if a.Status != store.DeployAttemptStatusSucceeded || !docker.SameImageRef(a.Image, svc.Image) {
				return nil, nil, nil
			}
			return svc, a, nil
		}
		if a.Status == store.DeployAttemptStatusRunning {
			return nil, nil, nil
		}
	}
	return nil, nil, nil
}

func (w *Watcher) judgeSmoke(ctx context.Context, job *smokeJob) {
	id, rep := job.attempt.ID, job.report
	streak := w.smokeStreaks[id]
	if streak.status != rep.Status {
		streak = smokeStreak{status: rep.Status}
	}
	streak.n++
	w.smokeStreaks[id] = streak
	if rep.Status != store.SmokePassed && streak.n < job.attempts {
		return
	}
	// The app may have changed while it was asked: never act on an old answer.
	svc, attempt, err := w.liveRelease(ctx, job.svc.Name, id)
	if err != nil {
		w.logger().Error("deploywatch: smoke checks: reload app failed", slog.String("service", job.svc.Name), slog.String("error", err.Error()))
		return
	}
	if svc == nil {
		return
	}
	// So may the operator's mind: checks turned off or a stopped watch win.
	settings, _, ok, err := w.smokeWanted(ctx, svc.Name, id)
	if err != nil {
		w.logger().Error("deploywatch: smoke checks: reload settings failed", slog.String("service", svc.Name), slog.String("error", err.Error()))
		return
	}
	if !ok {
		return
	}
	// Stored before anything is rolled back, so a release is judged once.
	first, err := w.Store.RecordSmokeRun(ctx, store.DeploySmokeRun{
		DeployAttemptID: id, ServiceName: svc.Name, Trigger: store.SmokeTriggerAuto, Status: rep.Status,
		Attempts: streak.n, Message: rep.Message, Results: rep.Results, FinishedAt: w.clock(),
	})
	if err != nil {
		w.logger().Error("deploywatch: record smoke run failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
		return
	}
	delete(w.smokeStreaks, id)
	if !first {
		return
	}
	switch rep.Status {
	case store.SmokePassed:
		w.record(ctx, attempt, deploysafety.PhaseSmoke, deploysafety.StatusPassed, "", rep.Message)
	case store.SmokeSkipped:
		w.record(ctx, attempt, deploysafety.PhaseSmoke, deploysafety.StatusInfo, "", "smoke checks skipped: "+rep.Message)
		if settings.OnFailure == store.SmokeOnFailureRollback {
			w.notify(ctx, svc.Name, svc.Image, "smoke checks skipped: "+rep.Message+"; this release was not checked and will not be rolled back by them")
		}
	default:
		w.record(ctx, attempt, deploysafety.PhaseSmoke, deploysafety.StatusFailed, deploysafety.ReasonSmokeFailed, rep.Message)
		if settings.OnFailure == store.SmokeOnFailureRollback {
			w.trip(ctx, svc, attempt, deploysafety.Effective{AutoRollback: true}, deploysafety.ReasonSmokeFailed, rep.Message)
			w.soft.forget(id)
			return
		}
		w.notify(ctx, svc.Name, svc.Image, deploysafety.ReasonSmokeFailed+": "+rep.Message+"; the release keeps serving")
	}
}

var _ SmokeRunner = (*deploysmoke.Runner)(nil)
