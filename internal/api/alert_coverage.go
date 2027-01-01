package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Failure types of the alert coverage grid.
const (
	coverDown         = "down"
	coverCrashLoop    = "crash_loop"
	coverDeployFailed = "deploy_failed"
	coverBackupFailed = "backup_failed"
	coverDisk         = "disk"
)

// coverDefaultsOff marks a cell whose built-in alert the master switch has turned off.
const coverDefaultsOff = "defaults_off"

// Cell states: covered reaches someone, silent has a rule that tells nobody, off has no rule.
const (
	coverCovered = "covered"
	coverSilent  = "silent"
	coverOff     = "off"
	coverNA      = "na"
)

var coverageFailures = []string{coverDown, coverCrashLoop, coverDeployFailed, coverBackupFailed, coverDisk}

// The first kind of each list is the one a new rule or route uses.
var appCoverageKinds = map[string][]alerting.Kind{
	coverDown:         {alerting.KindAppUnhealthy},
	coverCrashLoop:    {alerting.KindCrashloop},
	coverDeployFailed: {alerting.KindDeployFailed},
	coverDisk:         {alerting.KindVolumeUsage},
}

var databaseCoverageKinds = map[string][]alerting.Kind{
	coverDown:         {alerting.KindDatabaseDown},
	coverCrashLoop:    {alerting.KindDatabaseCrashLoop},
	coverBackupFailed: {alerting.KindBackupFailed, alerting.KindDatabaseBackupFailing},
	coverDisk:         {alerting.KindDatabaseDiskGrowth, alerting.KindDatabaseDisk},
}

type alertCoverageCell struct {
	Failure string `json:"failure"`
	State   string `json:"state"`
	// Kind is the alert kind that would cover this cell.
	Kind string `json:"kind,omitempty"`
	// DefaultRuleID names the built-in alert that covers this failure.
	DefaultRuleID string `json:"default_rule_id,omitempty"`
	// Reason is no_volume, no_schedule, unsupported or defaults_off.
	Reason string `json:"reason,omitempty"`
}

type alertCoverageRow struct {
	Type  string              `json:"type"`
	Name  string              `json:"name"`
	Cells []alertCoverageCell `json:"cells"`
}

type alertCoverageResource struct {
	Failures []string           `json:"failures"`
	Rows     []alertCoverageRow `json:"rows"`
	// Silent and Off count the cells where nobody is told.
	Silent int `json:"silent"`
	Off    int `json:"off"`
}

type coveragePreviewStore interface {
	ListPreviewEnvironments(ctx context.Context) ([]store.PreviewEnvironment, error)
	ListPreviewEphemeralDatabasesByPreview(ctx context.Context, previewEnvironmentID string) ([]store.PreviewEphemeralDatabase, error)
	ListServicesByApp(ctx context.Context, appID string) ([]store.DesiredService, error)
	GetAppByName(ctx context.Context, name string) (store.App, error)
}

type coverageData struct {
	rules      []alerting.Rule
	routes     []store.AlertRoute
	channels   map[string]alerting.NotificationChannel
	owners     map[string]*store.ResourceOwner
	defaultsOn bool
}

// reaches says whether an alert from rule, about app when it is app scoped, has anywhere to go.
func (d *coverageData) reaches(rule alerting.Rule, app string) bool {
	// ref: 132f64f59fe4
	if alerting.HasDestination(rule) {
		return true
	}
	severity := rule.Severity
	if severity == "" {
		severity = alerting.SeverityWarning
	}
	s := alerting.RouteSubject{Severity: severity, Kind: string(rule.Kind)}
	if app != "" && !alerting.IsDefaultRule(rule) {
		s.App = app
		if o := d.owners[app]; o != nil {
			s.ProjectID, s.TeamID = o.ProjectID, o.TeamID
		}
	}
	return len(alerting.PlanRoutes(d.routes, d.channels, s, "", false).Deliver) > 0
}

// cell reads one resource and failure. applies says whether a non default rule watches this resource.
func (d *coverageData) cell(failure, app string, kinds []alerting.Kind, applies func(alerting.Rule) bool) alertCoverageCell {
	c := alertCoverageCell{Failure: failure, State: coverOff, Kind: string(kinds[0])}
	for _, r := range d.rules {
		if !slices.Contains(kinds, r.Kind) {
			continue
		}
		isDefault := alerting.IsDefaultRule(r)
		if isDefault {
			if !d.defaultsOn {
				c.Reason = coverDefaultsOff
				continue
			}
			// A route made for this cell must match the default rule's own kind.
			if c.DefaultRuleID == "" || r.ID < c.DefaultRuleID {
				c.DefaultRuleID, c.Kind = r.ID, string(r.Kind)
			}
		} else if !applies(r) {
			continue
		}
		switch {
		case c.State == coverCovered || (!r.Enabled && !r.OwnEnabled):
		case r.Enabled && d.reaches(r, app):
			c.State = coverCovered
		default:
			c.State = coverSilent
		}
	}
	if c.State == coverCovered {
		c.Reason = ""
	}
	return c
}

func (rt *Router) loadCoverageData(ctx context.Context, lister ruleLister) (*coverageData, error) {
	rules, err := lister.ListRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	d := &coverageData{rules: rules, channels: map[string]alerting.NotificationChannel{},
		defaultsOn: rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAlertsDefaultsEnabled)}
	routing, ok := rt.apps.(alertRouteStore)
	if !ok || rt.notificationChannels == nil {
		return d, nil
	}
	if d.routes, err = routing.ListAlertRoutes(ctx); err != nil {
		return nil, fmt.Errorf("list alert routes: %w", err)
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list notification channels: %w", err)
	}
	for _, c := range channels {
		d.channels[c.ID] = c
	}
	if d.owners, err = routing.OwnersOfApps(ctx); err != nil {
		return nil, fmt.Errorf("list app owners: %w", err)
	}
	return d, nil
}

// coveragePreviews names preview apps and databases, which the built-in alerts leave out.
func (rt *Router) coveragePreviews(ctx context.Context) (apps, databases map[string]bool, err error) {
	apps, databases = map[string]bool{}, map[string]bool{}
	src, ok := rt.apps.(coveragePreviewStore)
	if !ok || rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAlertsIncludePreviews) {
		return apps, databases, nil
	}
	previews, err := src.ListPreviewEnvironments(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list preview environments: %w", err)
	}
	for _, p := range previews {
		dbs, err := src.ListPreviewEphemeralDatabasesByPreview(ctx, p.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("list preview databases: %w", err)
		}
		for _, d := range dbs {
			databases[d.DatabaseName] = true
		}
		apps[p.PreviewAppID] = true
		app, err := src.GetAppByName(ctx, p.PreviewAppID)
		if err != nil {
			continue
		}
		services, err := src.ListServicesByApp(ctx, app.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("list preview services: %w", err)
		}
		for _, s := range services {
			apps[s.Name] = true
		}
	}
	return apps, databases, nil
}

func (rt *Router) coverageAppRows(r *http.Request, d *coverageData, skip map[string]bool) ([]alertCoverageRow, error) {
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	byName := map[string]store.DesiredService{}
	names := []string{}
	for _, s := range services {
		if !skip[s.Name] {
			byName[s.Name] = s
			names = append(names, s.Name)
		}
	}
	slices.Sort(names)
	var rows []alertCoverageRow
	for _, name := range rt.visibleApps(r, names) {
		row := alertCoverageRow{Type: "app", Name: name}
		for _, f := range coverageFailures {
			kinds, ok := appCoverageKinds[f]
			switch {
			case !ok:
				row.Cells = append(row.Cells, alertCoverageCell{Failure: f, State: coverNA, Reason: "unsupported"})
			case f == coverDisk && len(byName[name].Volumes) == 0:
				row.Cells = append(row.Cells, alertCoverageCell{Failure: f, State: coverNA, Reason: "no_volume"})
			default:
				row.Cells = append(row.Cells, d.cell(f, name, kinds, func(rule alerting.Rule) bool {
					return rule.ResourceID == resourceIDForApp(name)
				}))
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (rt *Router) coverageDatabaseRows(r *http.Request, d *coverageData, skip map[string]bool) ([]alertCoverageRow, error) {
	if rt.databases == nil {
		return nil, nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	readable, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	slices.SortFunc(dbs, func(a, b store.DesiredDatabase) int { return strings.Compare(a.Name, b.Name) })
	var rows []alertCoverageRow
	for _, db := range dbs {
		if skip[db.Name] {
			continue
		}
		ok, err := readable(databaseRef(db.Name))
		if err != nil {
			return nil, fmt.Errorf("authorize database %q: %w", db.Name, err)
		}
		if !ok {
			continue
		}
		row := alertCoverageRow{Type: "database", Name: db.Name}
		for _, f := range coverageFailures {
			kinds, ok := databaseCoverageKinds[f]
			switch {
			case !ok:
				row.Cells = append(row.Cells, alertCoverageCell{Failure: f, State: coverNA, Reason: "unsupported"})
			case f == coverBackupFailed && db.BackupSchedule == "":
				row.Cells = append(row.Cells, alertCoverageCell{Failure: f, State: coverNA, Reason: "no_schedule"})
			default:
				row.Cells = append(row.Cells, d.cell(f, "", kinds, func(rule alerting.Rule) bool {
					if rule.ResourceID == dbstats.ResourceID(db.Name) || rule.BackupDatabaseName == db.Name {
						return true
					}
					// A rule that names no database checks all of them.
					return rule.ResourceID == alerting.DefaultRuleResource && rule.BackupDatabaseName == ""
				}))
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (rt *Router) handleAlertCoverage(w http.ResponseWriter, r *http.Request) {
	lister, ok := rt.alertRules.(ruleLister)
	if !ok {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}
	d, err := rt.loadCoverageData(r.Context(), lister)
	if err != nil {
		rt.internalError(w, "api: alert coverage failed", err)
		return
	}
	skipApps, skipDatabases, err := rt.coveragePreviews(r.Context())
	if err != nil {
		rt.internalError(w, "api: alert coverage failed", err)
		return
	}
	apps, err := rt.coverageAppRows(r, d, skipApps)
	if err != nil {
		rt.internalError(w, "api: alert coverage failed", err)
		return
	}
	databases, err := rt.coverageDatabaseRows(r, d, skipDatabases)
	if err != nil {
		rt.internalError(w, "api: alert coverage failed", err)
		return
	}
	out := alertCoverageResource{Failures: coverageFailures, Rows: append(append([]alertCoverageRow{}, apps...), databases...)}
	for _, row := range out.Rows {
		for _, c := range row.Cells {
			switch c.State {
			case coverSilent:
				out.Silent++
			case coverOff:
				out.Off++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
