package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	scheduleKindBackup      = "backup"
	scheduleKindTask        = "task"
	scheduleKindRestart     = "restart"
	scheduleKindDeploy      = "deploy"
	scheduleKindSleep       = "sleep"
	scheduleKindWake        = "wake"
	scheduleKindMaintenance = "maintenance"
	scheduleKindPipeline    = "pipeline"
	scheduleKindSQL         = "sql"

	scheduleMaxDays = 31
	backupCronZone  = "UTC"
)

type scheduleOverviewStore interface {
	ListScheduledDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListBaseBackupScheduledDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListScheduledServiceVolumes(ctx context.Context) ([]store.ServiceVolumeBackupConfig, error)
	ListScheduledComposeServices(ctx context.Context) ([]store.ComposeServiceBackup, error)
	ListEnabledScheduledTasks(ctx context.Context) ([]store.ScheduledTask, error)
	ListEnabledAppSchedules(ctx context.Context) ([]store.AppSchedule, error)
	ListScheduledDeploys(ctx context.Context, serviceName string, statuses []string, limit int) ([]store.ScheduledDeploy, error)
	ListDueAppRestartSchedules(ctx context.Context, now string, limit int) ([]store.AppRestartSchedule, error)
}

type scheduleEntry struct {
	Kind         string   `json:"kind"`
	ResourceType string   `json:"resource_type"`
	Targets      []string `json:"targets"`
	Label        string   `json:"label,omitempty"`
	At           string   `json:"at"`
	EndsAt       string   `json:"ends_at,omitempty"`
	// Timezone is the zone the cron is read in, set where it is not one the user picked.
	Timezone string `json:"timezone,omitempty"`
	// RunPath is the endpoint that runs this schedule now, only where the caller may call it.
	RunPath string `json:"run_path,omitempty"`
	run     scheduleRun
	at      time.Time
	// id keys calendar events; it is not part of the response.
	id string
}

type scheduleOverviewResponse struct {
	From  string          `json:"from"`
	To    string          `json:"to"`
	Days  int             `json:"days"`
	Items []scheduleEntry `json:"items"`
	// Truncated means at least one schedule has more runs in range than were listed.
	Truncated bool `json:"truncated"`
}

type scheduleBuilder struct {
	now, end  time.Time
	perItem   int
	items     []scheduleEntry
	truncated bool
}

func (b *scheduleBuilder) add(e scheduleEntry, at time.Time) {
	// ref: d4d0db68b552
	if e.Targets == nil {
		e.Targets = []string{}
	}
	e.at, e.At = at, at.UTC().Format(time.RFC3339)
	b.items = append(b.items, e)
}

// cron appends the runs of expr from first (zero means the next one) until the end of the range.
func (b *scheduleBuilder) cron(e scheduleEntry, expr string, loc *time.Location, first time.Time) {
	s, err := cronexpr.Parse(expr)
	if expr == "" || err != nil {
		return
	}
	t := first
	if t.IsZero() {
		t = cronexpr.NextInLocation(s, b.now, loc)
	}
	for n := 0; !t.IsZero() && t.Before(b.end); n++ {
		if n == b.perItem {
			b.truncated = true
			return
		}
		b.add(e, t)
		t = cronexpr.NextInLocation(s, t, loc)
	}
}

func scheduleLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func (rt *Router) scheduleSetting(ctx context.Context, key string, def int) int {
	if rt.runtimeSettings == nil {
		return def
	}
	if n := rt.runtimeSettings.Int(ctx, key); n > 0 {
		return n
	}
	return def
}

// handleScheduleOverview lists upcoming backups, jobs, restarts, deploys, sleep, maintenance and scheduled SQL the caller can see.
func (rt *Router) handleScheduleOverview(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.databases.(scheduleOverviewStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "the schedule timeline is not available")
		return
	}
	days := rt.scheduleSetting(r.Context(), runtimesettings.KeyScheduleOverviewDays, 7)
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > scheduleMaxDays {
			writeError(w, http.StatusBadRequest, "days must be between 1 and "+strconv.Itoa(scheduleMaxDays))
			return
		}
		days = n
	}
	now := time.Now().UTC()
	b := &scheduleBuilder{now: now, end: now.Add(time.Duration(days) * 24 * time.Hour),
		perItem: rt.scheduleSetting(r.Context(), runtimesettings.KeyScheduleOverviewPerItem, 25)}

	canApp, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: schedules: app visibility", err)
		return
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: schedules: database visibility", err)
		return
	}
	if err := errors.Join(
		rt.addBackupSchedules(r.Context(), b, st, canApp, canDB),
		rt.addAppSchedules(r.Context(), b, st, canApp),
		rt.addMaintenanceSchedules(r, b, canApp),
		rt.addCallerPipelineSchedules(r, b, canApp),
		rt.addSQLSchedules(r, b),
	); err != nil {
		rt.internalError(w, "api: schedules", err)
		return
	}
	if !rt.addSleepSchedules(w, r, b) {
		return
	}
	slices.SortStableFunc(b.items, func(x, y scheduleEntry) int {
		if c := x.at.Compare(y.at); c != 0 {
			return c
		}
		return strings.Compare(x.Kind+strings.Join(x.Targets, ","), y.Kind+strings.Join(y.Targets, ","))
	})
	if b.items == nil {
		b.items = []scheduleEntry{}
	}
	if err := rt.offerScheduleRuns(r, b.items); err != nil {
		rt.internalError(w, "api: schedules: run access", err)
		return
	}
	writeJSON(w, http.StatusOK, scheduleOverviewResponse{From: now.Format(time.RFC3339),
		To: b.end.Format(time.RFC3339), Days: days, Items: b.items, Truncated: b.truncated})
}

func (rt *Router) addBackupSchedules(ctx context.Context, b *scheduleBuilder, st scheduleOverviewStore, canApp, canDB func(string) bool) error {
	dbs, err := st.ListScheduledDatabases(ctx)
	if err != nil {
		return fmt.Errorf("database backups: %w", err)
	}
	// Backup crons with no zone of their own run in UTC, whatever zone the server is in.
	for _, d := range dbs {
		if canDB(d.Name) {
			zone := d.BackupTimezone
			if zone == "" {
				zone = backupCronZone
			}
			b.cron(scheduleEntry{Kind: scheduleKindBackup, ResourceType: "database", Targets: []string{d.Name}, Timezone: zone, run: databaseScheduleRun(d.Name, "/backups")}, d.BackupSchedule, scheduleLocation(zone), time.Time{})
		}
	}
	base, err := st.ListBaseBackupScheduledDatabases(ctx)
	if err != nil {
		return fmt.Errorf("base backups: %w", err)
	}
	for _, d := range base {
		if canDB(d.Name) && !d.BackupPaused {
			b.cron(scheduleEntry{Kind: scheduleKindBackup, ResourceType: "database", Targets: []string{d.Name}, Label: "base", Timezone: backupCronZone, run: databaseScheduleRun(d.Name, "/base-backups")}, d.BaseBackupSchedule, time.UTC, time.Time{})
		}
	}
	vols, err := st.ListScheduledServiceVolumes(ctx)
	if err != nil {
		return fmt.Errorf("volume backups: %w", err)
	}
	for _, v := range vols {
		if canApp(v.ServiceName) && !v.BackupPaused {
			zone := cmp.Or(v.BackupTimezone, backupCronZone)
			b.cron(scheduleEntry{Kind: scheduleKindBackup, ResourceType: "app", Targets: []string{v.ServiceName}, Label: v.VolumeName, Timezone: zone,
				run: appScheduleRun(AbilityWriteSensitive, v.ServiceName, "/volumes/"+url.PathEscape(v.VolumeName)+"/backups")}, v.BackupSchedule, scheduleLocation(zone), time.Time{})
		}
	}
	compose, err := st.ListScheduledComposeServices(ctx)
	if err != nil {
		return fmt.Errorf("compose backups: %w", err)
	}
	for _, c := range compose {
		if canApp(c.App) && c.Enabled && !c.BackupPaused {
			zone := cmp.Or(c.BackupTimezone, backupCronZone)
			b.cron(scheduleEntry{Kind: scheduleKindBackup, ResourceType: "app", Targets: []string{c.App}, Label: c.Service, Timezone: zone,
				run: appScheduleRun(AbilityWriteSensitive, c.App, "/compose-db-services/"+url.PathEscape(c.Service)+"/backups")}, c.BackupSchedule, scheduleLocation(zone), time.Time{})
		}
	}
	return nil
}

func (rt *Router) addAppSchedules(ctx context.Context, b *scheduleBuilder, st scheduleOverviewStore, canApp func(string) bool) error {
	tasks, err := st.ListEnabledScheduledTasks(ctx)
	if err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	for _, t := range tasks {
		if canApp(t.ServiceName) {
			b.cron(scheduleEntry{Kind: scheduleKindTask, ResourceType: "app", Targets: []string{t.ServiceName}, Label: t.Name,
				run: appScheduleRun(AbilityRoot, t.ServiceName, "/scheduled-tasks/"+url.PathEscape(t.ID)+"/run")}, t.Schedule, scheduleLocation(t.Timezone), time.Time{})
		}
	}
	restarts, err := st.ListDueAppRestartSchedules(ctx, b.end.Format(time.RFC3339), 10000)
	if err != nil {
		return fmt.Errorf("restarts: %w", err)
	}
	for _, s := range restarts {
		if !canApp(s.AppName) {
			continue
		}
		next, perr := time.Parse(time.RFC3339, s.NextRunAt)
		if perr != nil || next.Before(b.now) {
			next = time.Time{}
		}
		b.cron(scheduleEntry{Kind: scheduleKindRestart, ResourceType: "app", Targets: []string{s.AppName}}, s.Schedule, scheduleLocation(s.Timezone), next)
	}
	deploys, err := st.ListEnabledAppSchedules(ctx)
	if err != nil {
		return fmt.Errorf("scheduled redeploys: %w", err)
	}
	for _, s := range deploys {
		if !canApp(s.ServiceName) {
			continue
		}
		e := scheduleEntry{Kind: scheduleKindDeploy, ResourceType: "app", Targets: []string{s.ServiceName}, Label: s.Branch}
		if s.RunAt == nil {
			b.cron(e, s.Cron, scheduleLocation(s.Timezone), time.Time{})
		} else if s.CompletedAt == nil && s.RunAt.After(b.now) && s.RunAt.Before(b.end) {
			b.add(e, *s.RunAt)
		}
	}
	once, err := st.ListScheduledDeploys(ctx, "", []string{store.ScheduledDeployPending}, 0)
	if err != nil {
		return fmt.Errorf("scheduled deploys: %w", err)
	}
	for _, d := range once {
		if canApp(d.ServiceName) && d.RunAt.After(b.now) && d.RunAt.Before(b.end) {
			b.add(scheduleEntry{Kind: scheduleKindDeploy, ResourceType: "app", Targets: []string{d.ServiceName}, Label: d.Ref}, d.RunAt)
		}
	}
	return nil
}

func (rt *Router) addCallerPipelineSchedules(r *http.Request, b *scheduleBuilder, canApp func(string) bool) error {
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return fmt.Errorf("pipeline caller: %w", err)
	}
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return fmt.Errorf("pipeline caller scope: %w", err)
	}
	return rt.addPipelineSchedules(r.Context(), b, scheduleViewer{principalType, principalID, abilities, policies, scope.teams, canApp})
}

// scheduleViewer is the resolved principal that pipeline runs are filtered for.
type scheduleViewer struct {
	principalType, principalID string
	abilities                  []string
	policies                   []store.Policy
	teams                      *teamScope
	canApp                     func(string) bool
}

// seesPipelineOwner mirrors the pipeline routes: instance is root only, scoped
// owners are hidden from environment limited callers.
func (rt *Router) seesPipelineOwner(ctx context.Context, v scheduleViewer, scope, projectID string) (bool, error) {
	if scope == store.PipelineScopeInstance && (!hasAbility(v.abilities, AbilityRoot) || (v.teams != nil && !v.teams.instance)) {
		return false, nil
	}
	vis, err := rt.principalVisibility(ctx, v.principalType, v.principalID)
	if err != nil || vis.Restricted {
		return false, err
	}
	if scope == store.PipelineScopeInstance {
		return true, nil
	}
	if db := rt.teamDB(); v.teams != nil && db != nil {
		teamID, err := db.TeamOfProject(ctx, projectID)
		if errors.Is(err, store.ErrProjectNotFound) {
			return false, nil
		}
		if err != nil || !v.teams.allowsProject(teamID, projectID) {
			return false, err
		}
	}
	allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, v.principalType, v.principalID, v.abilities, v.policies, AbilityRead, "project:"+projectID)
	return allowed && !hidden, err
}

// addPipelineSchedules lists the runs of enabled pipelines' cron triggers, in
// server local time like pipeline.Scheduler.
func (rt *Router) addPipelineSchedules(ctx context.Context, b *scheduleBuilder, v scheduleViewer) error {
	if rt.pipelineStore == nil {
		return nil
	}
	pipes, err := rt.pipelineStore.ListPipelines(ctx, "")
	if err != nil {
		return fmt.Errorf("pipelines: %w", err)
	}
	owners := map[string]*pipelineOwner{}
	cached, seen := scheduleCrons.Load(), scheduleCronsByYAML{}
	// The list is every pipeline, so replacing the cache with what it held bounds its size.
	defer scheduleCrons.Store(&seen)
	for _, p := range pipes {
		if !p.Enabled {
			continue
		}
		crons := pipelineCrons(cached, seen, p.YAML)
		if len(crons) == 0 {
			continue
		}
		scope, projectID := store.ParsePipelineOwner(p.AppName)
		e := scheduleEntry{Kind: scheduleKindPipeline, ResourceType: scope, Label: p.Name, id: p.ID}
		if scope == store.PipelineScopeApp {
			if !v.canApp(p.AppName) {
				continue
			}
			e.Targets = []string{p.AppName}
		} else {
			owner := owners[p.AppName]
			if owner == nil {
				owner, err = rt.resolvePipelineOwner(ctx, v, scope, projectID)
				if err != nil {
					return fmt.Errorf("pipeline access: %w", err)
				}
				owners[p.AppName] = owner
			}
			if !owner.visible {
				continue
			}
			if projectID != "" {
				e.Targets = []string{owner.label}
			}
		}
		for _, expr := range crons {
			b.cron(e, expr, time.Local, time.Time{})
		}
	}
	return nil
}

// scheduleCronsByYAML maps a definition's hash to its cron triggers, empty when invalid.
type scheduleCronsByYAML map[[sha256.Size]byte][]string

var scheduleCrons atomic.Pointer[scheduleCronsByYAML]

// pipelineCrons skips re-parsing and schema checking a definition seen last time.
func pipelineCrons(cached *scheduleCronsByYAML, seen scheduleCronsByYAML, yaml string) []string {
	key := sha256.Sum256([]byte(yaml))
	crons, ok := seen[key]
	if !ok && cached != nil {
		crons, ok = (*cached)[key]
	}
	if !ok {
		if def, issues := pipeline.Validate([]byte(yaml)); len(issues) == 0 {
			crons = def.On.Schedule
		}
	}
	seen[key] = crons
	return crons
}

// pipelineOwner is what one request needs to know about a project or instance owner.
type pipelineOwner struct {
	visible bool
	label   string
}

func (rt *Router) resolvePipelineOwner(ctx context.Context, v scheduleViewer, scope, projectID string) (*pipelineOwner, error) {
	ok, err := rt.seesPipelineOwner(ctx, v, scope, projectID)
	if err != nil {
		return nil, err
	}
	o := &pipelineOwner{visible: ok}
	if ok && projectID != "" {
		o.label = rt.projectLabel(ctx, projectID)
	}
	return o, nil
}

// addSQLSchedules lists the caller's own scheduled SQL, or everyone's for an administrator, without the statement.
func (rt *Router) addSQLSchedules(r *http.Request, b *scheduleBuilder) error {
	list, err := rt.visibleSQLSchedules(r)
	if err != nil {
		return fmt.Errorf("scheduled sql: %w", err)
	}
	for _, s := range list {
		if s.Enabled {
			b.cron(scheduleEntry{Kind: scheduleKindSQL, ResourceType: "database", Targets: []string{s.DatabaseName}, Label: s.Name}, s.Cron, scheduleLocation(s.Timezone), time.Time{})
		}
	}
	return nil
}

// projectLabel is the project's name, or its id when the name cannot be read.
func (rt *Router) projectLabel(ctx context.Context, id string) string {
	if rt.projects != nil {
		if p, err := rt.projects.GetProject(ctx, id); err == nil {
			return p.Name
		}
	}
	return id
}

// addMaintenanceSchedules follows GET /api/v1/scheduled-maintenance: team tenants,
// who cannot call it, only see windows on apps they can read.
func (rt *Router) addMaintenanceSchedules(r *http.Request, b *scheduleBuilder, canApp func(string) bool) error {
	st := rt.scheduledMaintenance
	if st == nil {
		return nil
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return fmt.Errorf("maintenance caller: %w", err)
	}
	teams, err := rt.principalTeamScope(r.Context(), principalType, principalID)
	if err != nil {
		return fmt.Errorf("maintenance team scope: %w", err)
	}
	tenant := teams != nil && !teams.instance
	windows, err := st.ListMaintenanceWindows(r.Context(), b.now)
	if err != nil {
		return fmt.Errorf("maintenance windows: %w", err)
	}
	for _, win := range windows {
		appScoped := win.Scope == store.MaintenanceScopeApp
		if !win.StartsAt.Before(b.end) || (appScoped && !canApp(win.Target)) || (!appScoped && tenant) {
			continue
		}
		e := scheduleEntry{Kind: scheduleKindMaintenance, ResourceType: win.Scope, Label: win.Title}
		if win.Target != "" {
			e.Targets = []string{win.Target}
		}
		if !win.Ongoing {
			e.EndsAt = win.EndsAt.UTC().Format(time.RFC3339)
		}
		start := win.StartsAt
		if start.Before(b.now) {
			start = b.now
		}
		b.add(e, start)
	}
	return nil
}

// addSleepSchedules lists only schedules whose every target the caller can read.
func (rt *Router) addSleepSchedules(w http.ResponseWriter, r *http.Request, b *scheduleBuilder) bool {
	st, ok := rt.databases.(sleepScheduleStore)
	if !ok {
		return true
	}
	list, ok := rt.visibleSchedules(w, r, st, AbilityRead)
	if !ok {
		return false
	}
	for _, s := range list {
		if !s.Enabled {
			continue
		}
		targets := append(slices.Clone(s.Apps), s.Databases...)
		loc := scheduleLocation(s.Timezone)
		b.cron(scheduleEntry{Kind: scheduleKindSleep, Targets: targets, Label: s.Name}, s.SleepCron, loc, time.Time{})
		b.cron(scheduleEntry{Kind: scheduleKindWake, Targets: targets, Label: s.Name}, s.WakeCron, loc, time.Time{})
	}
	return true
}
