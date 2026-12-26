package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/schedulespread"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// Why a schedule stays, and what to look at before moving one.
const (
	spreadReasonNotPlain = "not_plain"
	spreadReasonDeclared = "declared_in_file"
	spreadReasonChained  = "chained"
	spreadReasonFixed    = "fixed"
	spreadReasonNoAccess = "no_access"
	spreadReasonOfficeHr = "office_hours"
	spreadReasonBaseCopy = "base_backup"
	spreadReasonNoRoom   = "no_room"

	spreadWarnMaintenance = "maintenance_window"
	spreadWarnFreeze      = "deploy_freeze"
	spreadWarnZone        = "zone_shifts"
)

// spreadEntry is one live schedule and how its own route changes it.
type spreadEntry struct {
	row    apiclient.SpreadRow
	loc    *time.Location
	group  string
	method string
	path   string
	// body builds the update request of the schedule's own route for a new cron.
	body func(cron string) any
}

type spreadSet struct {
	rt      *Router
	r       *http.Request
	entries []*spreadEntry
	hidden  int
	nodeOf  map[string]string
	allowed func(ability string, ref resourceRef) bool
	fixed   map[string]bool
}

func (s *spreadSet) add(e *spreadEntry, ability string, ref resourceRef) {
	// ref: 9a46679f0012
	e.row.Warnings = []string{}
	if e.row.Timezone == "" {
		e.row.Timezone = "UTC"
	}
	if e.loc == nil {
		e.loc = scheduleLocation(e.row.Timezone)
	}
	switch _, _, plain := schedulespread.Plain(e.row.OldCron); {
	case s.fixed[e.row.ID]:
		e.row.Reason = spreadReasonFixed
	case e.row.Reason != "":
	case !plain:
		e.row.Reason = spreadReasonNotPlain
	case !s.allowed(ability, ref):
		e.row.Reason = spreadReasonNoAccess
	}
	s.entries = append(s.entries, e)
}

// spreadCollect lists the caller's visible recurring schedules of the wanted kinds (none means all).
func (rt *Router) spreadCollect(r *http.Request, kinds []string) (*spreadSet, error) {
	ctx := r.Context()
	st, ok := rt.databases.(scheduleOverviewStore)
	if !ok {
		return nil, errors.New("the schedule list is not available")
	}
	canApp, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return nil, fmt.Errorf("app visibility: %w", err)
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, fmt.Errorf("database visibility: %w", err)
	}
	s := &spreadSet{rt: rt, r: r, nodeOf: map[string]string{}, fixed: map[string]bool{}}
	for _, id := range strings.FieldsFunc(rt.runtimeSettings.String(ctx, runtimesettings.KeyScheduleSpreadFixed), func(c rune) bool { return c == ',' || c == ' ' || c == '\n' }) {
		s.fixed[id] = true
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("apps: %w", err)
	}
	for _, a := range apps {
		s.nodeOf["app:"+a.Name] = a.NodeID
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("databases: %w", err)
	}
	for _, d := range dbs {
		s.nodeOf["database:"+d.Name] = d.NodeID
	}
	preds := map[string]func(resourceRef) (bool, error){}
	s.allowed = func(ability string, ref resourceRef) bool {
		p := preds[ability]
		if p == nil {
			made, perr := rt.authorizeRefPredicate(r, ability)
			if perr != nil {
				return false
			}
			p, preds[ability] = made, made
		}
		ok, aerr := p(ref)
		return aerr == nil && ok
	}
	want := func(kind string) bool { return len(kinds) == 0 || slices.Contains(kinds, kind) }
	if want(scheduleKindBackup) {
		if err := s.backups(ctx, st, canApp, canDB); err != nil {
			return nil, err
		}
	}
	if want(scheduleKindTask) {
		if err := s.jobs(ctx, st, canApp); err != nil {
			return nil, err
		}
	}
	if want(scheduleKindRestart) {
		if err := s.restarts(ctx, st, canApp); err != nil {
			return nil, err
		}
	}
	if want(scheduleKindDeploy) {
		if err := s.deploys(ctx, st, canApp); err != nil {
			return nil, err
		}
	}
	if want(scheduleKindSQL) {
		if err := s.sql(); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(s.entries, func(a, b *spreadEntry) int { return strings.Compare(a.row.ID, b.row.ID) })
	return s, nil
}

func (s *spreadSet) row(id, kind, resourceType, target, label, cron, zone string) *spreadEntry {
	group := resourceType + ":" + target
	return &spreadEntry{group: group, row: apiclient.SpreadRow{
		ID: id, Kind: kind, Target: target, Label: label, Server: s.nodeOf[group], Timezone: zone, OldCron: cron,
	}}
}

// Backup crons with no zone of their own run in UTC, whatever zone the server is in.
func (s *spreadSet) utc(e *spreadEntry) {
	e.loc, e.row.Timezone = time.UTC, "UTC"
}

func (s *spreadSet) backups(ctx context.Context, st scheduleOverviewStore, canApp, canDB func(string) bool) error {
	dbs, err := st.ListScheduledDatabases(ctx)
	if err != nil {
		return fmt.Errorf("database backups: %w", err)
	}
	for _, d := range dbs {
		if d.BackupPaused {
			continue
		}
		if !canDB(d.Name) {
			s.hidden++
			continue
		}
		e := s.row("backup-db:"+d.Name, scheduleKindBackup, "database", d.Name, "", d.BackupSchedule, d.BackupTimezone)
		e.method, e.path = http.MethodPut, "/api/v1/databases/"+url.PathEscape(d.Name)+"/backup-schedule"
		e.body = func(cron string) any {
			return setBackupScheduleRequest{TargetID: d.BackupTargetID, Schedule: cron, Retain: d.BackupRetain, RetainDays: d.BackupRetainDays, Timezone: d.BackupTimezone}
		}
		s.add(e, AbilityWriteSensitive, databaseRef(d.Name))
	}
	base, err := st.ListBaseBackupScheduledDatabases(ctx)
	if err != nil {
		return fmt.Errorf("base backups: %w", err)
	}
	for _, d := range base {
		if d.BackupPaused || !canDB(d.Name) {
			continue
		}
		e := s.row("base-backup:"+d.Name, scheduleKindBackup, "database", d.Name, "base", d.BaseBackupSchedule, "")
		s.utc(e)
		e.row.Reason = spreadReasonBaseCopy
		s.add(e, AbilityWriteSensitive, databaseRef(d.Name))
	}
	vols, err := st.ListScheduledServiceVolumes(ctx)
	if err != nil {
		return fmt.Errorf("volume backups: %w", err)
	}
	for _, v := range vols {
		if v.BackupPaused {
			continue
		}
		if !canApp(v.ServiceName) {
			s.hidden++
			continue
		}
		e := s.row("backup-volume:"+v.ServiceName+"/"+v.VolumeName, scheduleKindBackup, "app", v.ServiceName, v.VolumeName, v.BackupSchedule, v.BackupTimezone)
		if v.BackupTimezone == "" {
			s.utc(e)
		}
		e.method, e.path = http.MethodPut, "/api/v1/apps/"+url.PathEscape(v.ServiceName)+"/volumes/"+url.PathEscape(v.VolumeName)+"/backup-schedule"
		e.body = func(cron string) any {
			return setVolumeBackupScheduleRequest{TargetID: v.BackupTargetID, Schedule: cron, Retain: v.BackupRetain, RetainDays: v.BackupRetainDays, SqlitePath: v.SqlitePath, Timezone: &v.BackupTimezone}
		}
		s.add(e, AbilityWriteSensitive, appRef(v.ServiceName))
	}
	compose, err := st.ListScheduledComposeServices(ctx)
	if err != nil {
		return fmt.Errorf("compose backups: %w", err)
	}
	for _, c := range compose {
		if !c.Enabled || c.BackupPaused {
			continue
		}
		if !canApp(c.App) {
			s.hidden++
			continue
		}
		e := s.row("backup-compose:"+c.App+"/"+c.Service, scheduleKindBackup, "app", c.App, c.Service, c.BackupSchedule, c.BackupTimezone)
		if c.BackupTimezone == "" {
			s.utc(e)
		}
		e.method, e.path = http.MethodPut, "/api/v1/apps/"+url.PathEscape(c.App)+"/compose-db-services/"+url.PathEscape(c.Service)+"/backup-schedule"
		e.body = func(cron string) any {
			enabled := c.Enabled
			return composeDBBackupScheduleRequest{TargetID: c.BackupTargetID, Schedule: cron, Retain: c.BackupRetain, RetainDays: c.BackupRetainDays, Enabled: &enabled, Timezone: &c.BackupTimezone}
		}
		s.add(e, AbilityWriteSensitive, appRef(c.App))
	}
	return nil
}

func (s *spreadSet) jobs(ctx context.Context, st scheduleOverviewStore, canApp func(string) bool) error {
	tasks, err := st.ListEnabledScheduledTasks(ctx)
	if err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	chained := map[string]bool{}
	if c, ok := s.rt.scheduledTasks.(interface {
		ListScheduledTaskChains(ctx context.Context) (map[string]string, error)
	}); ok {
		chains, cerr := c.ListScheduledTaskChains(ctx)
		if cerr != nil {
			return fmt.Errorf("job chains: %w", cerr)
		}
		for after, before := range chains {
			chained[after], chained[before] = true, true
		}
	}
	for _, t := range tasks {
		if t.Schedule == "" {
			continue
		}
		if !canApp(t.ServiceName) {
			s.hidden++
			continue
		}
		e := s.row("task:"+t.ServiceName+"/"+t.ID, scheduleKindTask, "app", t.ServiceName, t.Name, t.Schedule, t.Timezone)
		e.method, e.path = http.MethodPut, "/api/v1/apps/"+url.PathEscape(t.ServiceName)+"/jobs/"+url.PathEscape(t.ID)
		e.body = func(cron string) any { return map[string]string{"schedule": cron} }
		switch {
		case t.Source == store.ScheduledTaskSourceSpec:
			e.row.Reason = spreadReasonDeclared
		case chained[t.ID]:
			e.row.Reason = spreadReasonChained
		}
		s.add(e, AbilityRoot, appRef(t.ServiceName))
	}
	return nil
}

func (s *spreadSet) restarts(ctx context.Context, st scheduleOverviewStore, canApp func(string) bool) error {
	far := time.Now().UTC().AddDate(1, 0, 0).Format(time.RFC3339)
	restarts, err := st.ListDueAppRestartSchedules(ctx, far, 10000)
	if err != nil {
		return fmt.Errorf("restarts: %w", err)
	}
	for _, sch := range restarts {
		if !canApp(sch.AppName) {
			s.hidden++
			continue
		}
		action, _ := scheduleAction(sch.Action)
		e := s.row("restart:"+sch.AppName+"/"+action, scheduleKindRestart, "app", sch.AppName, action, sch.Schedule, sch.Timezone)
		e.method, e.path = http.MethodPut, "/api/v1/apps/"+url.PathEscape(sch.AppName)+"/restart-schedule"
		e.body = func(cron string) any {
			return setAppRestartScheduleRequest{Schedule: cron, Timezone: sch.Timezone, Action: action}
		}
		// Stop and start set the hours an app is up, which is not load to move.
		if action != store.AppScheduleActionRestart {
			e.row.Reason = spreadReasonOfficeHr
		}
		s.add(e, AbilityDeploy, appRef(sch.AppName))
	}
	return nil
}

func (s *spreadSet) deploys(ctx context.Context, st scheduleOverviewStore, canApp func(string) bool) error {
	deploys, err := st.ListEnabledAppSchedules(ctx)
	if err != nil {
		return fmt.Errorf("scheduled redeploys: %w", err)
	}
	for _, sch := range deploys {
		if sch.RunAt != nil {
			continue
		}
		if !canApp(sch.ServiceName) {
			s.hidden++
			continue
		}
		e := s.row("deploy:"+sch.ServiceName, scheduleKindDeploy, "app", sch.ServiceName, sch.Branch, sch.Cron, sch.Timezone)
		e.method, e.path = http.MethodPut, "/api/v1/apps/"+url.PathEscape(sch.ServiceName)+"/schedule"
		e.body = func(cron string) any {
			enabled := true
			return setAppScheduleRequest{Cron: cron, Branch: sch.Branch, Timezone: sch.Timezone, Enabled: &enabled}
		}
		s.add(e, AbilityWriteSensitive, appRef(sch.ServiceName))
	}
	return nil
}

func (s *spreadSet) sql() error {
	list, err := s.rt.visibleSQLSchedules(s.r)
	if err != nil {
		return fmt.Errorf("scheduled sql: %w", err)
	}
	for _, sch := range list {
		if !sch.Enabled {
			continue
		}
		e := s.row("sql:"+sch.DatabaseName+"/"+sch.ID, scheduleKindSQL, "database", sch.DatabaseName, sch.Name, sch.Cron, sch.Timezone)
		e.method, e.path = http.MethodPatch, "/api/v1/databases/"+url.PathEscape(sch.DatabaseName)+"/sql-schedules/"+url.PathEscape(sch.ID)
		e.body = func(cron string) any { return map[string]string{"cron": cron} }
		s.add(e, AbilityReadSensitive, databaseRef(sch.DatabaseName))
	}
	return nil
}

// spreadCandidates are the minutes of the window e may move to without adding or skipping a run,
// outside the backup run window, or past the longest allowed gap between backups.
func (rt *Router) spreadCandidates(ctx context.Context, e *spreadEntry, window string, step int, now time.Time) []int {
	start, end, ok, err := runtimesettings.ParseBackupWindow(window)
	if err != nil || !ok || e.row.Reason != "" {
		return nil
	}
	inside := func(m, from, to int) bool {
		if from < to {
			return m >= from && m < to
		}
		return m >= from || m < to
	}
	sched, err := cronexpr.Parse(e.row.OldCron)
	if err != nil {
		return nil
	}
	current := schedulespread.MinuteOf(cronexpr.NextInLocation(sched, now, e.loc), time.Local)
	runStart, runEnd, runLimited := 0, 0, false
	maxLater := -1
	if e.row.Kind == scheduleKindBackup {
		runStart, runEnd, runLimited, err = runtimesettings.ParseBackupWindow(rt.runtimeSettings.String(ctx, runtimesettings.KeyBackupRunWindow))
		if err != nil {
			runLimited = false
		}
		// A daily backup moved later leaves one longer gap, which must not trip the missing backup warning.
		spare := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyAlertsDatabaseBackupWindow) - 24*time.Hour
		maxLater = int(max(spare, 0) / time.Minute)
	}
	var out []int
	for offset := 0; offset < (end-start+24*60)%(24*60); offset += step {
		m := (start + offset) % (24 * 60)
		if runLimited && !inside(m, runStart, runEnd) || maxLater >= 0 && m-current > maxLater {
			continue
		}
		if _, ok := schedulespread.Shift(e.row.OldCron, e.loc, time.Local, now, m); ok {
			out = append(out, m)
		}
	}
	return out
}

// spreadWarnings says what could close the old or new time. A flagged row is never applied unless picked by hand.
func (rt *Router) spreadWarnings(ctx context.Context, e *spreadEntry, times []time.Time) ([]string, error) {
	out := []string{}
	if schedulespread.ZoneDrifts(e.loc, time.Local, times[0]) {
		out = append(out, spreadWarnZone)
	}
	if rt.scheduledMaintenance != nil {
		windows, err := rt.scheduledMaintenance.ListMaintenanceWindows(ctx, time.Now())
		if err != nil {
			return nil, fmt.Errorf("maintenance windows: %w", err)
		}
		if slices.ContainsFunc(windows, func(w store.MaintenanceWindow) bool {
			if w.Scope == store.MaintenanceScopeApp && e.group != "app:"+w.Target {
				return false
			}
			return slices.ContainsFunc(times, func(t time.Time) bool { return !t.Before(w.StartsAt) && (w.Ongoing || t.Before(w.EndsAt)) })
		}) {
			out = append(out, spreadWarnMaintenance)
		}
	}
	if e.row.Kind == scheduleKindDeploy && rt.deploySafety != nil {
		for _, t := range times {
			status, err := deploy.CheckFreeze(ctx, rt.deploySafety, e.row.Target, t)
			if err != nil || status.Frozen {
				out = append(out, spreadWarnFreeze)
				break
			}
		}
	}
	return out, nil
}
