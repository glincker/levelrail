package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	// restoreScheduleCreator marks the points the worker made; retention touches only these.
	// Manual creators pass through manualRestoreActor, so no user or token name can equal it.
	restoreScheduleCreator   = "system:restore-schedule"
	restoreScheduleLabel     = "scheduled"
	restoreScheduleActorID   = "restore-schedule"
	restoreScheduleActorName = "restore schedule"
)

// restoreSchedule is one project's entry in the projects.restore_schedules setting.
type restoreSchedule struct {
	Enabled bool   `json:"enabled"`
	Cron    string `json:"cron"`
	Keep    int    `json:"keep"`
}

type restoreScheduleResource struct {
	restoreSchedule
	NextRunAt  string `json:"next_run_at,omitempty"`
	LastRunAt  string `json:"last_run_at,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	LastError  string `json:"last_error,omitempty"`
}

var (
	restoreScheduleMu       sync.Mutex
	restoreScheduleInflight = map[string]bool{}
)

func parseRestoreSchedules(raw string) (map[string]restoreSchedule, error) {
	// ref: db99919b3e31
	out := map[string]restoreSchedule{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("restore schedules: %w", err)
	}
	return out, nil
}

func (rt *Router) loadRestoreSchedules(ctx context.Context) map[string]restoreSchedule {
	if rt.runtimeSettings == nil {
		return map[string]restoreSchedule{}
	}
	out, err := parseRestoreSchedules(rt.runtimeSettings.String(ctx, runtimesettings.KeyProjectRestoreSchedules))
	if err != nil {
		rt.logger.Warn("api: restore schedules unreadable", slog.String("error", err.Error()))
		return map[string]restoreSchedule{}
	}
	return out
}

// restoreScheduleBook is the saved setting as a strict parse: unreadable JSON is an error, not an empty book.
func (rt *Router) restoreScheduleBook(ctx context.Context) (map[string]restoreSchedule, error) {
	return parseRestoreSchedules(rt.runtimeSettings.String(ctx, runtimesettings.KeyProjectRestoreSchedules))
}

// checkGap holds a schedule to the shortest interval, shared by save and the worker.
func (s restoreSchedule) checkGap(minGap time.Duration) error {
	sched, err := cronexpr.Parse(s.Cron)
	if err != nil {
		return fmt.Errorf("cron: %w", err)
	}
	first := sched.Next(time.Now())
	if second := sched.Next(first); first.IsZero() || second.IsZero() || second.Sub(first) < minGap {
		return fmt.Errorf("cron must leave at least %d minutes between runs", int(minGap/time.Minute))
	}
	return nil
}

// validate holds a saved schedule to a real cron, a shortest interval and the retention cap.
func (s restoreSchedule) validate(minGap time.Duration, maxKeep int) error {
	if err := s.checkGap(minGap); err != nil {
		return err
	}
	if s.Keep < 1 || s.Keep > maxKeep {
		return fmt.Errorf("keep must be from 1 to %d", maxKeep)
	}
	return nil
}

// due is true when the cron has fired since the last scheduled point; a failed point counts, so a bad run retries on the next fire, not every tick.
func (s restoreSchedule) due(last, now time.Time) bool {
	sched, err := cronexpr.Parse(s.Cron)
	if err != nil {
		return false
	}
	if last.IsZero() {
		return true
	}
	next := sched.Next(last)
	return !next.IsZero() && !next.After(now)
}

func latestScheduledPoint(points []store.ProjectRestorePoint) (store.ProjectRestorePoint, bool) {
	for _, p := range points {
		if p.CreatedBy == restoreScheduleCreator {
			return p, true
		}
	}
	return store.ProjectRestorePoint{}, false
}

func (rt *Router) restoreScheduleResourceFor(ctx context.Context, projectID string, s restoreSchedule) restoreScheduleResource {
	res := restoreScheduleResource{restoreSchedule: s}
	if sched, err := cronexpr.Parse(s.Cron); err == nil && s.Enabled {
		res.NextRunAt = sched.Next(time.Now()).UTC().Format(time.RFC3339)
	}
	points, err := rt.projectRestorePoints.ListProjectRestorePoints(ctx, projectID)
	if err != nil {
		return res
	}
	if last, ok := latestScheduledPoint(points); ok {
		res.LastRunAt, res.LastStatus, res.LastError = last.CreatedAt, last.Status, last.Error
	}
	return res
}

// handleGetRestoreSchedule returns the project's scheduled restore point settings and last run (GET .../restore-schedule).
func (rt *Router) handleGetRestoreSchedule(w http.ResponseWriter, r *http.Request) {
	p, ok := rt.loadRestorePointProject(w, r)
	if !ok {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "project not found"), projectRef(p.ID)) {
		return
	}
	writeJSON(w, http.StatusOK, rt.restoreScheduleResourceFor(r.Context(), p.ID, rt.loadRestoreSchedules(r.Context())[p.ID]))
}

// handlePutRestoreSchedule saves the schedule for a project (PUT .../restore-schedule). The saver must hold write
// access to everything the worker will capture, so a schedule never lends authority the saver lacks.
func (rt *Router) handlePutRestoreSchedule(w http.ResponseWriter, r *http.Request) {
	p, ok := rt.loadRestorePointProject(w, r)
	if !ok {
		return
	}
	var req restoreSchedule
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ctx := r.Context()
	minGap := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyProjectRestoreScheduleMinMins)) * time.Minute
	if err := req.validate(minGap, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyProjectRestorePointsMax)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sc, err := rt.loadRestorePointScope(ctx, rt.iacDoer(r), p.ID)
	if err != nil {
		rt.internalError(w, "api: restore schedule: scope failed", err, slog.String("id", p.ID))
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusNotFound, "project not found"), sc.refs(p.ID)...) || !rt.authorizeAgentRefs(w, r, sc.refs(p.ID)...) {
		return
	}
	restoreScheduleMu.Lock()
	defer restoreScheduleMu.Unlock()
	book, err := rt.restoreScheduleBook(ctx)
	if err != nil {
		rt.internalError(w, "api: restore schedule: saved schedules unreadable", err, slog.String("id", p.ID))
		return
	}
	book[p.ID] = req
	raw, _ := json.Marshal(book)
	val, _ := json.Marshal(string(raw))
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyProjectRestoreSchedules, val, rt.actorLabel(r)); err != nil {
		rt.internalError(w, "api: restore schedule: save failed", err, slog.String("id", p.ID))
		return
	}
	rt.auditRestoreSchedule(ctx, "project.restore_schedule.set", map[string]string{"project": p.ID, "cron": req.Cron})
	writeJSON(w, http.StatusOK, rt.restoreScheduleResourceFor(ctx, p.ID, req))
}

func (rt *Router) auditRestoreSchedule(ctx context.Context, action string, detail map[string]string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: restoreScheduleActorID, ActorName: restoreScheduleActorName, Ability: AbilityWriteSensitive, Method: "POST",
		Path: "/api/v1/projects/restore-schedule", StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: "system", Action: action, Detail: auditDetailJSON(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: restore schedule audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

// RunProjectRestoreScheduler takes the scheduled restore points until ctx ends.
func (rt *Router) RunProjectRestoreScheduler(ctx context.Context) {
	if rt.projectRestorePoints == nil || rt.projects == nil || rt.runtimeSettings == nil || rt.apps == nil || rt.databases == nil || rt.backupTargets == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyProjectRestoreScheduleTickSec)) * time.Second
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		rt.runDueRestoreSchedules(ctx, time.Now())
	})
}

// runDueRestoreSchedules starts every due project; at most the parallel setting capture at once. The wait group ends when they all finish.
func (rt *Router) runDueRestoreSchedules(ctx context.Context, now time.Time) *sync.WaitGroup {
	var wg sync.WaitGroup
	book := rt.loadRestoreSchedules(ctx)
	minGap := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyProjectRestoreScheduleMinMins)) * time.Minute
	slots := make(chan struct{}, max(1, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyProjectRestoreScheduleParallel)))
	for _, id := range slices.Sorted(maps.Keys(book)) {
		s := book[id]
		if !s.Enabled || s.checkGap(minGap) != nil {
			continue
		}
		points, err := rt.projectRestorePoints.ListProjectRestorePoints(ctx, id)
		if err != nil {
			continue
		}
		var last time.Time
		if pt, ok := latestScheduledPoint(points); ok {
			last, _ = time.Parse(time.RFC3339, pt.CreatedAt)
		}
		if !s.due(last, now) || !claimRestoreSchedule(id) {
			continue
		}
		wg.Add(1)
		go func() { //nolint:gosec // a capture outlives one tick, bounded by the restore point time limit
			defer wg.Done()
			defer releaseRestoreSchedule(id)
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			rt.runScheduleSafely(ctx, id, s, now)
		}()
	}
	return &wg
}

// runScheduleSafely keeps one project's panic or deleted project from stopping the worker.
func (rt *Router) runScheduleSafely(ctx context.Context, id string, s restoreSchedule, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			rt.logger.Error("api: scheduled restore point panicked", slog.String("project", id), slog.Any("panic", r))
		}
	}()
	_, err := rt.runScheduledRestorePoint(ctx, id, s, now)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrProjectNotFound):
		rt.dropRestoreSchedule(ctx, id)
	default:
		rt.logger.Warn("api: scheduled restore point not taken", slog.String("project", id), slog.String("error", err.Error()))
	}
}

// dropRestoreSchedule removes the entry of a deleted project so the worker stops retrying it.
func (rt *Router) dropRestoreSchedule(ctx context.Context, id string) {
	restoreScheduleMu.Lock()
	defer restoreScheduleMu.Unlock()
	book, err := rt.restoreScheduleBook(ctx)
	if err != nil {
		return
	}
	if _, ok := book[id]; !ok {
		return
	}
	delete(book, id)
	raw, _ := json.Marshal(book)
	val, _ := json.Marshal(string(raw))
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyProjectRestoreSchedules, val, restoreScheduleActorName); err != nil {
		rt.logger.Warn("api: restore schedule drop failed", slog.String("project", id), slog.String("error", err.Error()))
		return
	}
	rt.logger.Info("api: restore schedule dropped, project is gone", slog.String("project", id))
}

func claimRestoreSchedule(id string) bool {
	restoreScheduleMu.Lock()
	defer restoreScheduleMu.Unlock()
	if restoreScheduleInflight[id] {
		return false
	}
	restoreScheduleInflight[id] = true
	return true
}

func releaseRestoreSchedule(id string) {
	restoreScheduleMu.Lock()
	defer restoreScheduleMu.Unlock()
	delete(restoreScheduleInflight, id)
}

// runScheduledRestorePoint records one scheduled point and captures it with the scoped system caller.
// A reason it cannot capture is stored on a failed point, so the dashboard and the attention feed show it.
func (rt *Router) runScheduledRestorePoint(ctx context.Context, projectID string, s restoreSchedule, now time.Time) (store.ProjectRestorePoint, error) {
	if _, err := rt.projects.GetProject(ctx, projectID); err != nil {
		return store.ProjectRestorePoint{}, fmt.Errorf("project %s: %w", projectID, err)
	}
	apps, err := rt.apps.ListDesiredServicesByProject(ctx, projectID)
	if err != nil {
		return store.ProjectRestorePoint{}, fmt.Errorf("list apps: %w", err)
	}
	dbs, err := rt.databases.ListDesiredDatabasesByProject(ctx, projectID)
	if err != nil {
		return store.ProjectRestorePoint{}, fmt.Errorf("list databases: %w", err)
	}
	sc := restorePointScope{apps: apps}
	for _, d := range dbs {
		if restorePointEngine(d.Engine) {
			sc.databases = append(sc.databases, d.Name)
		}
	}
	id, err := newRestorePointID()
	if err != nil {
		return store.ProjectRestorePoint{}, err
	}
	pt := store.ProjectRestorePoint{ID: id, ProjectID: projectID, Label: restoreScheduleLabel, Status: store.RestorePointRunning, CreatedBy: restoreScheduleCreator, CreatedAt: now.UTC().Format(time.RFC3339), Items: []store.ProjectRestorePointItem{}}
	if err := rt.projectRestorePoints.CreateProjectRestorePoint(ctx, pt); err != nil {
		return pt, err
	}
	rt.auditRestoreSchedule(ctx, "project.restore_schedule.run", map[string]string{"project": projectID, "point": id})
	target, reason := rt.scheduledBackupTarget(ctx, sc)
	if reason != "" {
		pt.Status, pt.Error = store.RestorePointFailed, reason
		return pt, rt.projectRestorePoints.SetProjectRestorePointStatus(ctx, id, pt.Status, reason)
	}
	names := make([]string, 0, len(apps))
	for _, a := range apps {
		names = append(names, a.Name)
	}
	d := rt.restoreScheduleDoer(names, sc.databases)
	rt.captureRestorePoint(d, pt, target, sc)
	rt.pruneScheduledRestorePoints(ctx, d, projectID, s.Keep)
	got, err := rt.projectRestorePoints.GetProjectRestorePoint(ctx, projectID, id)
	if err != nil {
		return pt, err
	}
	return got, nil
}

// scheduledBackupTarget returns the first backup target, or the reason the point cannot be taken.
func (rt *Router) scheduledBackupTarget(ctx context.Context, sc restorePointScope) (string, string) {
	if len(sc.apps) == 0 && len(sc.databases) == 0 {
		return "", "skipped: the project has nothing to capture"
	}
	if !sc.needsBackup() {
		return "", ""
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return "", "skipped: backup targets could not be read"
	}
	if len(targets) == 0 {
		return "", "skipped: no backup target is configured"
	}
	return targets[0].ID, ""
}

// pruneScheduledRestorePoints applies keep to the points the worker made. Manual and safety points are never listed here:
// a failed point is dropped once a newer good one exists, and only the newest failure is kept otherwise.
func (rt *Router) pruneScheduledRestorePoints(ctx context.Context, d iac.Doer, projectID string, keep int) {
	points, err := rt.projectRestorePoints.ListProjectRestorePoints(ctx, projectID)
	if err != nil {
		return
	}
	keep = max(keep, 1) // a zero or negative keep must never delete every good point
	good, failedKept := 0, false
	for _, pt := range points {
		if pt.CreatedBy != restoreScheduleCreator || pt.Status == store.RestorePointRunning || pt.RestoreStatus == store.RestorePointRunning {
			continue
		}
		drop := false
		if pt.Status == store.RestorePointFailed {
			drop = good > 0 || failedKept
			failedKept = true
		} else {
			good++
			drop = good > keep
		}
		if !drop {
			continue
		}
		rt.releaseRestorePoint(ctx, d, pt)
		if err := rt.projectRestorePoints.DeleteProjectRestorePoint(ctx, projectID, pt.ID); err != nil {
			rt.logger.Warn("api: restore schedule: prune failed", slog.String("error", err.Error()), slog.String("id", pt.ID))
		}
	}
}

// restoreScheduleAttentionItems raises the newest scheduled point of a project when it failed or only partly captured.
func (rt *Router) restoreScheduleAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) || rt.projectRestorePoints == nil {
		return nil
	}
	may, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		rt.logger.Warn("api: attention feed: project visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for id, s := range rt.loadRestoreSchedules(r.Context()) {
		if ok, err := may(projectRef(id)); !s.Enabled || err != nil || !ok {
			continue
		}
		points, err := rt.projectRestorePoints.ListProjectRestorePoints(r.Context(), id)
		if err != nil {
			rt.logger.Warn("api: attention feed: list restore points failed", slog.String("project", id), slog.String("error", err.Error()))
			continue
		}
		last, ok := latestScheduledPoint(points)
		if !ok || last.Status == store.RestorePointReady || last.Status == store.RestorePointRunning {
			continue
		}
		it := feedItem(attention.Warning, kindRestoreNeeds, "restore-schedule/"+id, "Scheduled restore point "+last.Status+": "+last.Error, map[string]string{"project": id})
		it.Title = "Scheduled restore point for " + id + " did not complete"
		it.Link = "/projects/" + id
		it.Class = attention.ClassRecommendation
		items = append(items, it)
	}
	slices.SortFunc(items, func(a, b attention.Item) int { return strings.Compare(a.Subject, b.Subject) })
	return items
}
