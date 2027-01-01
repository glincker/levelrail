package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

const (
	reliabilityDefaultDays = 30
	reliabilityMaxDays     = 90
	reliabilityHistoryPage = 500
	reliabilityDayLayout   = "2006-01-02"
)

type reliabilityDay struct {
	Day           string `json:"day"`
	DeploysOK     int    `json:"deploys_ok"`
	DeploysFailed int    `json:"deploys_failed"`
	Restarts      int    `json:"restarts"`
	Alerts        int    `json:"alerts"`
	// Uptime is nil when no probe ran that day.
	Uptime *float64 `json:"uptime_percent"`
}

type reliabilityApp struct {
	Name string `json:"name"`
	// Uptime is nil when the app is not on the status page or has no probes.
	Uptime          *float64 `json:"uptime_percent"`
	Deploys         int      `json:"deploys"`
	DeploysFailed   int      `json:"deploys_failed"`
	DeploySuccess   *float64 `json:"deploy_success_percent"`
	Restarts        int      `json:"restarts"`
	OOMRestarts     int      `json:"oom_restarts"`
	Alerts          int      `json:"alerts"`
	RestoreState    string   `json:"restore_state"`
	RestoreProven   int      `json:"restore_proven"`
	RestoreTotal    int      `json:"restore_total"`
	RestoreProvenAt string   `json:"restore_proven_at,omitempty"`
	// RestartsTruncated is true when older restarts in the window were already trimmed.
	RestartsTruncated bool             `json:"restarts_truncated,omitempty"`
	Daily             []reliabilityDay `json:"daily"`
}

type reliabilityReport struct {
	From string           `json:"from"`
	To   string           `json:"to"`
	Days int              `json:"days"`
	Apps []reliabilityApp `json:"apps"`
}

type reliabilityWindow struct {
	from  time.Time
	now   time.Time
	index map[string]int
	days  []string
}

func newReliabilityWindow(now time.Time, days int) reliabilityWindow {
	// ref: 06531f6e0146
	now = now.UTC()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1-days)
	w := reliabilityWindow{from: from, now: now, index: map[string]int{}}
	for i := range days {
		d := from.AddDate(0, 0, i).Format(reliabilityDayLayout)
		w.days = append(w.days, d)
		w.index[d] = i
	}
	return w
}

// slot returns the day bucket of t, or false when t is outside the window.
func (w reliabilityWindow) slot(t time.Time) (int, bool) {
	i, ok := w.index[t.UTC().Format(reliabilityDayLayout)]
	return i, ok
}

func reliabilityPercent(good, total int) *float64 {
	if total == 0 {
		return nil
	}
	p := float64(int(float64(good)/float64(total)*10000+0.5)) / 100
	return &p
}

// reliabilityUptime fills each app's uptime from the status page probe counters.
func (rt *Router) reliabilityUptime(ctx context.Context, w reliabilityWindow, apps map[string]*reliabilityApp) error {
	if rt.statusPage == nil {
		return nil
	}
	src, ok := rt.statusPage.(statusDailySource)
	if !ok {
		return nil
	}
	comps, err := rt.statusPage.ListStatusComponents(ctx)
	if err != nil {
		return fmt.Errorf("list status components: %w", err)
	}
	daily, err := src.ListStatusDaily(ctx, w.days[0])
	if err != nil {
		return fmt.Errorf("list status daily: %w", err)
	}
	targets := map[string]string{}
	for _, c := range comps {
		if c.Kind == statuspage.KindApp && apps[c.Target] != nil {
			targets[c.ID] = c.Target
		}
	}
	// degraded samples count as up, the same as a probe that answered.
	type count struct{ up, all int }
	total := map[string]count{}
	for _, d := range daily {
		name, ok := targets[d.ComponentID]
		i, in := w.index[d.Day]
		if !ok || !in {
			continue
		}
		up, all := d.OK+d.Degraded, d.OK+d.Degraded+d.Down
		apps[name].Daily[i].Uptime = reliabilityPercent(up, all)
		c := total[name]
		total[name] = count{c.up + up, c.all + all}
	}
	for name, c := range total {
		apps[name].Uptime = reliabilityPercent(c.up, c.all)
	}
	return nil
}

func (rt *Router) reliabilityDeploys(ctx context.Context, w reliabilityWindow, names []string, apps map[string]*reliabilityApp) error {
	var batch map[string][]store.DeployAttempt
	if lister, ok := rt.deployAttempts.(interface {
		ListDeployAttemptsLightByService(ctx context.Context, names []string) (map[string][]store.DeployAttempt, error)
	}); ok {
		var err error
		if batch, err = lister.ListDeployAttemptsLightByService(ctx, names); err != nil {
			return fmt.Errorf("list deploy attempts: %w", err)
		}
	} else {
		batch = map[string][]store.DeployAttempt{}
		for _, n := range names {
			list, err := rt.deployAttempts.ListDeployAttempts(ctx, n)
			if err != nil {
				return fmt.Errorf("list deploy attempts of %q: %w", n, err)
			}
			batch[n] = list
		}
	}
	for name, list := range batch {
		app := apps[name]
		if app == nil {
			continue
		}
		for _, a := range list {
			i, ok := w.slot(a.StartedAt)
			if !ok {
				continue
			}
			switch a.Status {
			case store.DeployAttemptStatusSucceeded:
				app.Daily[i].DeploysOK++
			case store.DeployAttemptStatusFailed:
				app.Daily[i].DeploysFailed++
				app.DeploysFailed++
			default:
				continue
			}
			app.Deploys++
		}
		app.DeploySuccess = reliabilityPercent(app.Deploys-app.DeploysFailed, app.Deploys)
	}
	return nil
}

func (rt *Router) reliabilityRestarts(ctx context.Context, w reliabilityWindow, names []string, apps map[string]*reliabilityApp) error {
	lister, ok := rt.apps.(restartEventLister)
	if !ok {
		return nil
	}
	keep := rt.RuntimeSettings().Int(ctx, runtimesettings.KeyRestartHistoryKeep)
	for _, name := range names {
		events, err := lister.ListRestartEvents(ctx, name, keep)
		if err != nil {
			return fmt.Errorf("list restarts of %q: %w", name, err)
		}
		app := apps[name]
		inWindow := 0
		for _, e := range events {
			i, ok := w.slot(e.At)
			if !ok {
				continue
			}
			inWindow++
			app.Daily[i].Restarts++
			if e.OOMKilled {
				app.OOMRestarts++
			}
		}
		app.Restarts = inWindow
		app.RestartsTruncated = keep > 0 && len(events) >= keep && inWindow == len(events)
	}
	return nil
}

func (rt *Router) reliabilityAlerts(ctx context.Context, w reliabilityWindow, names []string, apps map[string]*reliabilityApp) error {
	if rt.alertNoise == nil || len(names) == 0 {
		return nil
	}
	f := alerting.HistoryFilter{Apps: names, Event: alerting.EventFired, Since: w.from, Limit: reliabilityHistoryPage}
	seen := map[string]bool{}
	for {
		rows, err := rt.alertNoise.ListHistory(ctx, f)
		if err != nil {
			return fmt.Errorf("list alert history: %w", err)
		}
		for _, e := range rows {
			// One firing has a row per channel it was sent to.
			key := e.RuleID + "|" + e.App + "|" + e.At.UTC().Format(time.RFC3339)
			app := apps[e.App]
			i, ok := w.slot(e.At)
			if app == nil || !ok || seen[key] {
				continue
			}
			seen[key] = true
			app.Alerts++
			app.Daily[i].Alerts++
		}
		if len(rows) < reliabilityHistoryPage {
			return nil
		}
		last := rows[len(rows)-1].At
		f.Before = &last
	}
}

func (rt *Router) reliabilityRestores(ctx context.Context, w reliabilityWindow, services []store.DesiredService, apps map[string]*reliabilityApp) error {
	hours := rt.globalDrillHours(ctx)
	interval := time.Duration(hours) * time.Hour
	if rt.backupProtection == nil {
		for _, svc := range services {
			apps[svc.Name].RestoreState = proofNone
		}
		return nil
	}
	rows, err := rt.backupProtection.Health(ctx)
	if err != nil {
		return fmt.Errorf("backup health: %w", err)
	}
	local := rt.localBackupTargetIDs(ctx)
	for _, svc := range services {
		got := rollUpRestoreProof(svc.Name, appRestoreProofFromRows(rows, local, svc, w.now, interval), hours)
		app := apps[svc.Name]
		app.RestoreState, app.RestoreProven, app.RestoreTotal, app.RestoreProvenAt = got.State, got.Proven, got.Total, got.LastProvenAt
	}
	return nil
}

// handleReliabilityReport handles GET /api/v1/reliability-report. Apps the
// caller cannot read are left out of every number.
func (rt *Router) handleReliabilityReport(w http.ResponseWriter, r *http.Request) {
	days := reliabilityDefaultDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > reliabilityMaxDays {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("days must be between 1 and %d", reliabilityMaxDays))
			return
		}
		days = n
	}
	ctx := r.Context()
	window := newReliabilityWindow(time.Now(), days)
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: reliability report: list apps", err)
		return
	}
	skip, _, err := rt.coveragePreviews(ctx)
	if err != nil {
		rt.internalError(w, "api: reliability report: previews", err)
		return
	}
	names := []string{}
	for _, s := range services {
		if !skip[s.Name] {
			names = append(names, s.Name)
		}
	}
	slices.Sort(names)
	names = rt.visibleApps(r, names)

	apps := map[string]*reliabilityApp{}
	for _, n := range names {
		app := &reliabilityApp{Name: n, Daily: make([]reliabilityDay, len(window.days))}
		for i, d := range window.days {
			app.Daily[i].Day = d
		}
		apps[n] = app
	}
	readable := slices.DeleteFunc(slices.Clone(services), func(s store.DesiredService) bool { return apps[s.Name] == nil })

	for _, step := range []func() error{
		func() error { return rt.reliabilityUptime(ctx, window, apps) },
		func() error { return rt.reliabilityDeploys(ctx, window, names, apps) },
		func() error { return rt.reliabilityRestarts(ctx, window, names, apps) },
		func() error { return rt.reliabilityAlerts(ctx, window, names, apps) },
		func() error { return rt.reliabilityRestores(ctx, window, readable, apps) },
	} {
		if err := step(); err != nil {
			rt.internalError(w, "api: reliability report failed", err)
			return
		}
	}

	out := reliabilityReport{From: window.days[0], To: window.days[len(window.days)-1], Days: days, Apps: []reliabilityApp{}}
	for _, n := range names {
		out.Apps = append(out.Apps, *apps[n])
	}
	writeJSON(w, http.StatusOK, out)
}
