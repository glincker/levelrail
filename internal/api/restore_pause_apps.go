package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	msgRestorePauseDenied = "you may not stop every app that uses this database, restore without pausing apps"

	// The database's history is open to people who may not see the app, so it names none.
	msgRestoreStopFailed = "an app that uses this database could not be stopped, nothing was restored"

	msgRestoreJobRunning = "a job of an app that uses this database is still running, wait until it ends, then restore. Nothing was changed."

	eventRestorePaused  = "Stopped for a database restore"
	eventRestoreResumed = "Started after a database restore"
)

// restorePauseStore keeps which apps a restore holds stopped, so a restart or a second restore knows.
type restorePauseStore interface {
	PauseAppForRestore(ctx context.Context, id, app string) error
	RestorePauseStarts(ctx context.Context, id, app string) (bool, error)
	EndRestoreAppPause(ctx context.Context, id, app string, left bool) error
	RestorePauseHeld(ctx context.Context, app string) (bool, error)
	VolumeWorkRunning(ctx context.Context, app string) (bool, error)
	ListAppsLeftStopped(ctx context.Context, database string) (map[string][]string, error)
}

type restorePause struct {
	rt    *Router
	store restorePauseStore
	actor string
	apps  []string
	held  []string
}

// planRestorePause lists the apps a restore of database would stop and refuses, before anything
// is touched, when any of them may not be stopped by this caller or could not be started again.
func (rt *Router) planRestorePause(w http.ResponseWriter, r *http.Request, database string) (*restorePause, bool) {
	// ref: 06f6e172e67e
	pauses, ok := rt.restoreHistory.(restorePauseStore)
	if rt.execRuntime == nil || !ok {
		writeError(w, http.StatusNotImplemented, "this control plane cannot pause apps, stop them first")
		return nil, false
	}
	users, err := rt.appsUsingDatabase(r.Context(), database)
	if err != nil {
		rt.internalError(w, "api: trigger restore: list apps of database", err, slog.String("database", database))
		return nil, false
	}
	var linked, targets []store.DesiredService
	var refs []resourceRef
	for _, name := range users {
		svc, err := rt.apps.GetDesiredService(r.Context(), name)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			rt.internalError(w, "api: trigger restore: load app", err, slog.String("name", name))
			return nil, false
		}
		linked = append(linked, *svc)
		up, err := rt.restorePauseNeeded(r.Context(), pauses, *svc)
		if err != nil {
			rt.internalError(w, "api: trigger restore: check app sleep", err, slog.String("name", name))
			return nil, false
		}
		if up && !rt.isStaticSiteApp(r.Context(), name) {
			targets = append(targets, *svc)
			refs = append(refs, appRef(name))
		}
	}
	// All rights first, so a refusal below never names an app the caller may not stop.
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusForbidden, msgRestorePauseDenied), refs...) {
		return nil, false
	}
	// Every linked app: a manual job run works while its app is stopped.
	if rt.refuseRunningJobs(w, r, linked) {
		return nil, false
	}
	p := &restorePause{rt: rt, store: pauses, actor: rt.eventActor(r), apps: []string{}}
	for _, svc := range targets {
		if rt.refuseRestorePause(w, r, svc) {
			return nil, false
		}
		p.apps = append(p.apps, svc.Name)
	}
	return p, true
}

// restorePauseNeeded reports whether svc could write during a restore: running, asleep (traffic
// wakes it) or held paused by another restore. An app stopped by hand stays as it is.
func (rt *Router) restorePauseNeeded(ctx context.Context, pauses restorePauseStore, svc store.DesiredService) (bool, error) {
	if !svc.Suspended {
		return true, nil
	}
	if held, err := pauses.RestorePauseHeld(ctx, svc.Name); err != nil || held {
		return held, err
	}
	return rt.appAsleep(ctx, svc.Name)
}

func (rt *Router) appAsleep(ctx context.Context, name string) (bool, error) {
	if rt.appSleep == nil {
		return false, nil
	}
	a, err := rt.appSleep.GetAppSleep(ctx, name)
	if err != nil {
		return false, err
	}
	return a.Sleeping, nil
}

// refuseRunningJobs answers 409 while a job of one of apps runs, since stopping the app does not end it.
func (rt *Router) refuseRunningJobs(w http.ResponseWriter, r *http.Request, apps []store.DesiredService) bool {
	var busy []string
	for _, svc := range apps {
		running, err := rt.appJobRunning(r.Context(), svc)
		if err != nil {
			rt.internalError(w, "api: trigger restore: look for running jobs", err, slog.String("name", svc.Name))
			return true
		}
		if running {
			busy = append(busy, svc.Name)
		}
	}
	if len(busy) == 0 {
		return false
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: trigger restore: app visibility", err)
		return true
	}
	msg := msgRestoreJobRunning
	if visible := slices.DeleteFunc(busy, func(app string) bool { return !canSee(app) }); len(visible) > 0 {
		msg += " Apps with a running job: " + strings.Join(visible, ", ")
	}
	writeError(w, http.StatusConflict, msg)
	return true
}

// appJobRunning reports whether a job run of svc is open, or its fresh container outlived the run's record.
func (rt *Router) appJobRunning(ctx context.Context, svc store.DesiredService) (bool, error) {
	runs, err := rt.scheduledTasks.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{ServiceName: svc.Name, Status: store.ScheduledTaskStatusRunning, Limit: 1})
	if err != nil || len(runs) > 0 {
		return len(runs) > 0, err
	}
	namer, ok := rt.scheduledTaskRunner.(interface {
		ContainerName(service, runID, taskID string) string
	})
	if !ok {
		return false, nil
	}
	// A server that is offline cannot be asked. A running app on one is refused anyway.
	if n, err := rt.offlineNodeFor(ctx, svc); err != nil || n != nil {
		return false, err
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return false, err
	}
	prefix := namer.ContainerName(svc.Name, "", "")
	containers, err := runtime.ListByPrefix(ctx, prefix)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(containers, func(c docker.ContainerState) bool {
		// The rest must be an id, or a job of app web-api would count for app web.
		rest := strings.TrimPrefix(c.Name, prefix)
		return c.Running && (strings.HasPrefix(rest, "jr-") || strings.HasPrefix(rest, "sct-"))
	}), nil
}

// refuseRestorePause applies the gates of a stop by hand, and those of the start that follows it.
func (rt *Router) refuseRestorePause(w http.ResponseWriter, r *http.Request, svc store.DesiredService) bool {
	name := svc.Name
	if rt.refuseK8sTargetLocalAction(w, r, name, "stop") || rt.refuseIfProtected(w, r, name) ||
		rt.refuseOfflineNode(r.Context(), w, svc, false) || rt.refuseVolumeWork(r.Context(), w, name) {
		return true
	}
	if err := backup.CheckNoImport(name); err != nil {
		writeImportBusy(w)
		return true
	}
	if writeDisruption(w, rt.checkDisruption(r, svc, disruptionStop)) {
		return true
	}
	reason, err := rt.unattendedStartReason(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: trigger restore: check app start", err, slog.String("name", name))
		return true
	}
	if reason != "" {
		writeError(w, http.StatusConflict, fmt.Sprintf("app %s could not be started again after the restore: %s", name, reason))
		return true
	}
	return false
}

// before stops the apps once the restore row and lock exist, then runs next.
func (p *restorePause) before(historyID string, next func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		for _, name := range p.apps {
			if err := p.stop(ctx, historyID, name); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				p.rt.logger.Error("api: restore: stop app", slog.String("name", name), slog.String("id", historyID), slog.String("error", err.Error()))
				return backup.PreRestoreRefusal(msgRestoreStopFailed)
			}
		}
		if next != nil {
			return next(ctx)
		}
		return nil
	}
}

// stop holds the app before stopping it, so nothing can start it again before resume.
func (p *restorePause) stop(ctx context.Context, historyID, name string) error {
	// Two restores must not tear the same containers down at once.
	defer lockAppName("restore-pause/" + name)()
	// Before the write, which may have landed even when it reports an error.
	p.held = append(p.held, name)
	err := p.store.PauseAppForRestore(ctx, historyID, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if busy, err := p.store.VolumeWorkRunning(ctx, name); err != nil {
		return err
	} else if busy {
		return errors.New(msgVolumeWorkRunning)
	}
	svc, err := p.rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	// Again, since a job may have begun after the plan. From here on the hold refuses new ones.
	if running, err := p.rt.appJobRunning(ctx, *svc); err != nil {
		return err
	} else if running {
		return errors.New(msgRestoreJobRunning) //nolint:staticcheck // user-facing sentences, shown as written
	}
	// Also for an app that is down already: its last stop or sleep may not have reached the containers yet.
	if err := p.rt.apps.UpdateServiceSuspended(store.WithRestorePause(ctx, historyID), name, true); err != nil {
		return err
	}
	if err := p.rt.teardownEverywhere(ctx, name); err != nil {
		return err
	}
	if !svc.Suspended {
		p.event(ctx, name, store.AppEventSuspend, eventRestorePaused, "")
	}
	return nil
}

// resume starts what this restore paused and records which apps it had to leave stopped.
func (p *restorePause) resume(ctx context.Context, historyID string) {
	for _, name := range slices.Backward(p.held) {
		p.end(ctx, historyID, name)
	}
	p.held = nil
}

func (p *restorePause) end(ctx context.Context, historyID, name string) {
	// A save takes the same lock, so none can slip in between the approval check and the start.
	defer lockAppName(name)()
	startErr := p.start(store.WithRestorePause(ctx, historyID), historyID, name)
	if startErr != nil {
		p.rt.logger.Error("api: restore: app left stopped", slog.String("name", name), slog.String("id", historyID), slog.String("error", startErr.Error()))
		p.event(ctx, name, store.AppEventSuspend, store.EventRestoreLeftStopped, "Start the app by hand once the reason it was held is settled.")
	}
	// Retried, because a pause that stays refuses every start until the next restart.
	if err := backup.FinishWithRetry(ctx, func() error {
		return p.store.EndRestoreAppPause(ctx, historyID, name, startErr != nil)
	}); err != nil {
		p.rt.logger.Error("api: restore: end pause of app", slog.String("name", name), slog.String("id", historyID), slog.String("error", err.Error()))
	}
}

// start brings name back up under the gates of a start nobody stands behind. nil also means that there
// was nothing to start: it slept, was stopped by hand, or another restore holds it and starts it later.
func (p *restorePause) start(ctx context.Context, historyID, name string) error {
	if starts, err := p.store.RestorePauseStarts(ctx, historyID, name); err != nil || !starts {
		return err
	}
	if err := backup.CheckNoImport(name); err != nil {
		return err
	}
	code, detail, err := p.rt.wakeHold(ctx, name)
	if err != nil {
		return err
	}
	if code != "" {
		return fmt.Errorf("%s: %s", code, detail)
	}
	svc, err := p.rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) || (err == nil && !svc.Suspended) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := p.rt.apps.UpdateServiceSuspended(ctx, name, false); err != nil {
		// A stop by hand or another restore may have taken over since the first look.
		if starts, serr := p.store.RestorePauseStarts(ctx, historyID, name); serr == nil && !starts {
			return nil
		}
		return err
	}
	p.event(ctx, name, store.AppEventResume, eventRestoreResumed, "")
	p.rt.nudgeReconciler()
	return nil
}

// leftStoppedNotes returns, by restore id, what the history of database says about apps left stopped. It
// names only the apps this caller may see.
func (rt *Router) leftStoppedNotes(r *http.Request, database string) (map[string]string, error) {
	pauses, ok := rt.restoreHistory.(restorePauseStore)
	if !ok {
		return nil, nil
	}
	left, err := pauses.ListAppsLeftStopped(r.Context(), database)
	if err != nil || len(left) == 0 {
		return nil, err
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	notes := make(map[string]string, len(left))
	for id, apps := range left {
		visible := slices.DeleteFunc(slices.Clone(apps), func(app string) bool { return !canSee(app) })
		var parts []string
		if len(visible) > 0 {
			parts = append(parts, "left stopped, start them by hand: "+strings.Join(visible, ", "))
		}
		if len(visible) < len(apps) {
			parts = append(parts, "apps you may not see were left stopped, ask an administrator")
		}
		notes[id] = strings.Join(parts, "; ")
	}
	return notes, nil
}

func (p *restorePause) event(ctx context.Context, name, kind, title, detail string) {
	s := p.rt.appEvents()
	if s == nil {
		return
	}
	if err := s.AddAppEvent(ctx, store.AppEvent{AppName: name, Kind: kind, Title: title, Detail: detail, Actor: p.actor}); err != nil {
		p.rt.logger.Warn("api: restore: record app event failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}
