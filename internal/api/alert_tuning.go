package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/maintenance"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	defaultTuningDays = 7
	// maxTuningDays bounds one check when the history is kept forever.
	maxTuningDays = 90
	// maxTuningItems bounds one apply request.
	maxTuningItems = 200
	// maxBacktestPoints keeps the chart series small.
	maxBacktestPoints = 480
	// maxTuningRestarts bounds the restart history read per app.
	maxTuningRestarts = 1000
)

// Actions a tuning row offers and an apply request may name.
const (
	tuneSetLimit   = "set_limit"
	tuneEndMute    = "end_mute"
	tuneRemoveRule = "remove"
)

// Results of one applied item.
const (
	tuneApplied    = "applied"
	tuneWouldApply = "would_apply"
	tuneChanged    = "changed"
	tuneRefused    = "refused"
	tuneNotFound   = "not_found"
	tuneInvalid    = "invalid"
	tuneFailed     = "failed"
)

// alertTuningStore is the part of the alerting database tuning needs beyond AlertRules.
type alertTuningStore interface {
	AlertRules
	ListRules(ctx context.Context) ([]alerting.Rule, error)
	RuleStatsSince(ctx context.Context, from time.Time) (map[string]alerting.RuleStats, error)
	SetRuleLimit(ctx context.Context, id, action string, was, now alerting.Limit) (bool, error)
}

type ruleLimitResource struct {
	Threshold float64 `json:"threshold"`
	// ForDuration is how long the condition must hold, such as 5m. Empty means at once.
	ForDuration string `json:"for_duration,omitempty"`
}

func toRuleLimitResource(l alerting.Limit) ruleLimitResource {
	// ref: b208549b8c1b
	out := ruleLimitResource{Threshold: l.Threshold}
	if l.ForDuration > 0 {
		out.ForDuration = l.ForDuration.String()
	}
	return out
}

func (l ruleLimitResource) limit() (alerting.Limit, error) {
	d, err := parseOptionalDuration(l.ForDuration)
	if err != nil {
		return alerting.Limit{}, fmt.Errorf("for_duration: %w", err)
	}
	// The rule stores whole seconds, so a finer value would never match what was shown.
	if d < 0 || d%time.Second != 0 {
		return alerting.Limit{}, errors.New("for_duration must be whole seconds, zero or more")
	}
	if math.IsNaN(l.Threshold) || math.IsInf(l.Threshold, 0) {
		return alerting.Limit{}, errors.New("threshold must be a number")
	}
	return alerting.Limit{Threshold: l.Threshold, ForDuration: d}, nil
}

type tuningSuggestion struct {
	ruleLimitResource
	// FiringsNow and FiringsThen compare the current and the suggested limit on the same past data.
	FiringsNow  int `json:"firings_now"`
	FiringsThen int `json:"firings_then"`
	// AtLeast means the counts come from averaged readings, so there may have been more.
	AtLeast bool `json:"at_least,omitempty"`
}

type tuningRow struct {
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name"`
	Kind     string `json:"kind"`
	App      string `json:"app,omitempty"`
	Severity string `json:"severity,omitempty"`
	// Finding is target_gone, always_muted, no_data, no_channel, flapping or noisy.
	Finding             string             `json:"finding"`
	Reason              string             `json:"reason"`
	Firings             int                `json:"firings"`
	Outcomes            map[string]int     `json:"outcomes,omitempty"`
	MedianFiringSeconds int                `json:"median_firing_seconds,omitempty"`
	LastFiredAt         *time.Time         `json:"last_fired_at,omitempty"`
	Metric              string             `json:"metric,omitempty"`
	Comparator          string             `json:"comparator,omitempty"`
	Current             *ruleLimitResource `json:"current,omitempty"`
	Suggestion          *tuningSuggestion  `json:"suggestion,omitempty"`
	// Actions the caller may apply: set_limit, end_mute, remove. Empty means look at the cause.
	Actions []string `json:"actions"`
	// SilenceID is the silence end_mute ends.
	SilenceID string `json:"silence_id,omitempty"`
	// SilenceBroad means that silence also mutes other alerts.
	SilenceBroad bool `json:"silence_broad,omitempty"`
	// Testable means the rule can be tested with another limit on past data.
	Testable bool `json:"testable,omitempty"`
}

type alertTuningResource struct {
	Days int       `json:"days"`
	From time.Time `json:"from"`
	// Checked is how many enabled rules the caller can read were looked at.
	Checked int         `json:"checked"`
	Rows    []tuningRow `json:"rows"`
}

func (rt *Router) alertTuning(w http.ResponseWriter) (alertTuningStore, bool) {
	s, ok := rt.alertRules.(alertTuningStore)
	if !ok || rt.alertNoise == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return nil, false
	}
	return s, true
}

// tuningDays reads the days parameter and caps it by how long history is kept.
func (rt *Router) tuningDays(r *http.Request) (int, error) {
	days := defaultTuningDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, errors.New("days must be a number from 1")
		}
		days = n
	}
	kept := maxTuningDays
	if n := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyAlertHistoryDays); n > 0 {
		kept = min(kept, n)
	}
	return min(days, kept), nil
}

func (rt *Router) tuningPolicy(ctx context.Context, days int) alerting.TuningPolicy {
	s := rt.runtimeSettings
	return alerting.TuningPolicy{Days: days, NoisyPerWeek: s.Int(ctx, runtimesettings.KeyAlertsTuningNoisyPerWeek),
		MutedFirings: s.Int(ctx, runtimesettings.KeyAlertsTuningMutedFirings), NoDataMinutes: s.Int(ctx, runtimesettings.KeyAlertsTuningNoDataMinutes)}
}

// handleListAlertTuning lists alert rules that need attention: too many firings, always muted, no data or nobody told.
func (rt *Router) handleListAlertTuning(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertTuning(w)
	if !ok {
		return
	}
	only := r.URL.Query().Get("app")
	if only != "" && !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(only)) {
		return
	}
	days, err := rt.tuningDays(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	check, err := rt.newTuningCheck(r, s, rt.tuningPolicy(r.Context(), days))
	if err != nil {
		rt.internalError(w, "api: alert tuning", err)
		return
	}
	res := alertTuningResource{Days: days, From: check.from.UTC(), Rows: []tuningRow{}}
	for i := range check.rules {
		row, seen, err := check.row(r.Context(), check.rules[i], only)
		if err != nil {
			rt.internalError(w, "api: alert tuning: check rule", err, slog.String("rule_id", check.rules[i].ID))
			return
		}
		if seen {
			res.Checked++
		}
		if row != nil {
			res.Rows = append(res.Rows, *row)
		}
	}
	sort.SliceStable(res.Rows, func(i, j int) bool { return res.Rows[i].Firings > res.Rows[j].Firings })
	check.suggest(r.Context(), res.Rows)
	writeJSON(w, http.StatusOK, res)
}

// tuningCheck holds what one check reads once and uses for every rule.
type tuningCheck struct {
	rt       *Router
	reader   *muteReader
	policy   alerting.TuningPolicy
	now      time.Time
	from     time.Time
	rules    []alerting.Rule
	stats    map[string]alerting.RuleStats
	services map[string]*store.DesiredService
	asleep   map[string]bool
	silences []alerting.Silence
	windows  []alerting.MaintenanceWindow
	// silent holds resource and metric pairs that sent nothing lately.
	silent map[string]bool
	// routes is read once, for the first rule without a destination of its own.
	routes *routeSnapshot
}

func (rt *Router) newTuningCheck(r *http.Request, s alertTuningStore, policy alerting.TuningPolicy) (*tuningCheck, error) {
	ctx, now := r.Context(), time.Now()
	c := &tuningCheck{rt: rt, policy: policy, now: now, from: now.AddDate(0, 0, -policy.Days), services: map[string]*store.DesiredService{}, asleep: map[string]bool{}}
	var err error
	if c.reader, err = rt.newMuteReader(r); err != nil {
		return nil, err
	}
	if c.rules, err = s.ListRules(ctx); err != nil {
		return nil, err
	}
	if c.stats, err = s.RuleStatsSince(ctx, c.from); err != nil {
		return nil, err
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for i := range svcs {
		c.services[svcs[i].Name] = &svcs[i]
	}
	if rt.appSleep != nil {
		rows, err := rt.appSleep.ListAppSleep(ctx)
		if err != nil {
			return nil, fmt.Errorf("list sleeping apps: %w", err)
		}
		for _, row := range rows {
			c.asleep[row.ServiceName] = row.Sleeping
		}
	}
	if c.silences, err = rt.alertNoise.ListActiveSilences(ctx, now); err != nil {
		return nil, err
	}
	if c.windows, err = rt.alertNoise.ListMaintenanceWindows(ctx); err != nil {
		return nil, err
	}
	c.silent = c.silentMetrics(ctx)
	return c, nil
}

func ruleAppName(r alerting.Rule) string {
	app, _ := strings.CutPrefix(r.ResourceID, "service:")
	if app == r.ResourceID {
		return ""
	}
	return app
}

// silentMetrics finds rules whose running app sent no reading. A failed read finds none, since a broken
// store says nothing about the app.
func (c *tuningCheck) silentMetrics(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if c.rt.telemetry == nil {
		return out
	}
	byMetric := map[string][]string{}
	for _, rule := range c.rules {
		svc := c.services[ruleAppName(rule)]
		if !rule.Enabled || rule.Kind != alerting.KindThreshold || !alerting.SteadyMetric(rule.Metric) || svc == nil || svc.Suspended || c.asleep[svc.Name] {
			continue
		}
		byMetric[rule.Metric] = append(byMetric[rule.Metric], rule.ResourceID)
	}
	since := c.now.Add(-time.Duration(c.policy.NoDataMinutes) * time.Minute)
	for metric, ids := range byMetric {
		samples, err := querySamples(ctx, c.rt.telemetry, ids, metric, since, c.now)
		if err != nil {
			c.rt.logger.Warn("api: alert tuning: read metrics failed", slog.String("metric", metric), slog.String("error", err.Error()))
			continue
		}
		heard := map[string]bool{}
		for _, s := range samples {
			heard[s.ResourceID] = true
		}
		for _, id := range ids {
			if !heard[id] {
				out[id+"|"+metric] = true
			}
		}
	}
	return out
}

func querySamples(ctx context.Context, source TelemetryQuerier, ids []string, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	if many, ok := source.(telemetry.ManyMetricsQuerier); ok {
		return many.QueryMetricsMany(ctx, ids, []string{metric}, from, to)
	}
	var out []telemetry.Sample
	for _, id := range ids {
		samples, err := source.QueryMetrics(ctx, id, metric, from, to)
		if err != nil {
			return nil, err
		}
		for _, s := range samples {
			s.ResourceID = id
			out = append(out, s)
		}
	}
	return out, nil
}

// row checks one rule. seen is false for a rule the caller cannot read, one that is off, or another app's.
func (c *tuningCheck) row(ctx context.Context, rule alerting.Rule, only string) (row *tuningRow, seen bool, err error) {
	apps, err := c.reader.ruleApps(ctx, &rule)
	if err != nil {
		return nil, false, err
	}
	hidden, err := c.reader.databaseHidden(&rule)
	if err != nil {
		return nil, false, err
	}
	app := ruleAppName(rule)
	if hidden || !rule.Enabled || !c.reader.sees(apps, len(apps) > 0) || (only != "" && !strings.EqualFold(only, app)) {
		return nil, false, nil
	}
	facts := alerting.TuningFacts{Rule: rule, Stats: c.stats[rule.ID]}
	if app != "" && c.services[app] == nil {
		_, err := c.rt.apps.GetDesiredService(ctx, app)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			return nil, false, fmt.Errorf("load app of rule: %w", err)
		}
		facts.TargetGone = err != nil
	}
	facts.NoData = c.silent[rule.ResourceID+"|"+rule.Metric]
	var mute alerting.MuteHit
	if facts.Stats.OnlySilenced() {
		mute, facts.Muted = c.muteOf(ctx, rule, app)
	}
	// Built-in rules are inbox only until email is set up, on purpose.
	if !alerting.HasDestination(rule) && !alerting.IsDefaultRule(rule) && !facts.TargetGone {
		routed, err := c.ruleIsRouted(ctx, rule)
		if err != nil {
			return nil, false, err
		}
		facts.NoChannel = !routed
	}
	finding := alerting.FindTuning(facts, c.policy)
	if finding == "" {
		return nil, true, nil
	}
	out := &tuningRow{RuleID: rule.ID, RuleName: rule.Name, Kind: string(rule.Kind), App: app, Severity: rule.Severity,
		Finding: string(finding), Reason: alerting.TuningReason(finding, facts, c.policy),
		Firings: facts.Stats.Firings, Outcomes: facts.Stats.Outcomes, MedianFiringSeconds: int(facts.Stats.MedianFiring / time.Second),
		Actions: []string{}, Testable: alerting.Replayable(rule) && !facts.TargetGone}
	if !facts.Stats.LastFired.IsZero() {
		out.LastFiredAt = &facts.Stats.LastFired
	}
	if rule.Kind == alerting.KindThreshold {
		current := toRuleLimitResource(alerting.RuleLimit(rule))
		out.Metric, out.Comparator, out.Current = rule.Metric, string(rule.Comparator), &current
	}
	why, err := c.reader.refusal(apps, len(apps) > 0, false)
	if err != nil {
		return nil, false, err
	}
	switch finding {
	case alerting.FindingAlwaysMuted:
		if err := c.offerEndMute(ctx, out, mute); err != nil {
			return nil, false, err
		}
		if why == "" {
			out.Actions = append(out.Actions, tuneRemoveRule)
		}
	case alerting.FindingTargetGone:
		if why == "" {
			out.Actions = append(out.Actions, tuneRemoveRule)
		}
	}
	return out, true, nil
}

func (c *tuningCheck) muteOf(ctx context.Context, rule alerting.Rule, app string) (alerting.MuteHit, bool) {
	ac := alerting.AlertContext{RuleID: rule.ID, Kind: string(rule.Kind), Metric: rule.Metric, Labels: rule.Labels, Severity: rule.Severity}
	if app != "" && !alerting.WatchesWholeServer(rule) {
		ac.App = app
		ac.NodeID, ac.NodeName = c.rt.appNode(ctx, app)
	}
	return alerting.FindMute(c.silences, c.windows, ac, c.now)
}

// offerEndMute adds the end action for a silence a person made. A mute made by maintenance ends with it.
func (c *tuningCheck) offerEndMute(ctx context.Context, row *tuningRow, mute alerting.MuteHit) error {
	if mute.Window {
		return nil
	}
	for _, s := range c.silences {
		if s.ID != mute.ID {
			continue
		}
		if silenceBelongsToMaintenance(s) {
			return nil
		}
		visible, _, change, err := c.reader.silence(ctx, s)
		if err != nil {
			return err
		}
		if visible && change {
			row.Actions, row.SilenceID = append(row.Actions, tuneEndMute), s.ID
			row.SilenceBroad = len(s.Matchers.RuleIDs) != 1
		}
		return nil
	}
	return nil
}

func silenceBelongsToMaintenance(s alerting.Silence) bool {
	_, domain := maintenance.SilenceDomain(s.CreatedBy)
	_, window := maintenance.SilenceWindow(s.CreatedBy)
	return domain || window
}

// ruleIsRouted reports whether an alert route sends the rule somewhere.
func (c *tuningCheck) ruleIsRouted(ctx context.Context, rule alerting.Rule) (bool, error) {
	if c.routes == nil {
		src, ok := c.rt.apps.(alertRouteStore)
		if !ok || c.rt.notificationChannels == nil {
			return false, nil
		}
		loaded, err := loadRouteSnapshot(ctx, src, c.rt.notificationChannels)
		if err != nil {
			return false, err
		}
		c.routes = loaded
	}
	if len(c.routes.routes) == 0 {
		return false, nil
	}
	subject, err := alerting.SubjectForRule(ctx, c.routes, rule)
	if err != nil {
		return false, err
	}
	plan, err := alerting.BuildRoutePlan(ctx, c.routes, c.routes, subject, "", false)
	return len(plan.Deliver) > 0, err
}

// routeSnapshot answers route planning for every rule of one check from a single read.
type routeSnapshot struct {
	routes   []store.AlertRoute
	channels []alerting.NotificationChannel
	owners   map[string]*store.ResourceOwner
}

func loadRouteSnapshot(ctx context.Context, src alertRouteStore, channels alerting.RouteChannelSource) (*routeSnapshot, error) {
	out := &routeSnapshot{}
	var err error
	if out.routes, err = src.ListAlertRoutes(ctx); err != nil || len(out.routes) == 0 {
		return out, err
	}
	if out.channels, err = channels.ListNotificationChannels(ctx); err != nil {
		return nil, err
	}
	out.owners, err = src.OwnersOfApps(ctx)
	return out, err
}

func (s *routeSnapshot) ListAlertRoutes(context.Context) ([]store.AlertRoute, error) {
	return s.routes, nil
}

func (s *routeSnapshot) OwnerOfApp(_ context.Context, name string) (*store.ResourceOwner, error) {
	return s.owners[name], nil
}

func (s *routeSnapshot) ListNotificationChannels(context.Context) ([]alerting.NotificationChannel, error) {
	return s.channels, nil
}

// crashedSince reports whether the app was killed for memory or crashed in the period, since then its alerts were right.
func (c *tuningCheck) crashedSince(ctx context.Context, app string) (bool, error) {
	lister, ok := c.rt.apps.(restartEventLister)
	if !ok {
		return false, nil
	}
	events, err := lister.ListRestartEvents(ctx, app, maxTuningRestarts)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(events, func(e store.RestartEvent) bool { return !e.At.Before(c.from) && alerting.CrashRestart(e) }), nil
}

// suggest replays the noisiest rules on past data and adds a calmer limit where one is safe.
func (c *tuningCheck) suggest(ctx context.Context, rows []tuningRow) {
	if c.rt.telemetry == nil {
		return
	}
	byID := make(map[string]alerting.Rule, len(c.rules))
	for _, rule := range c.rules {
		byID[rule.ID] = rule
	}
	left := c.rt.runtimeSettings.Int(ctx, runtimesettings.KeyAlertsTuningMaxSuggestions)
	for i := range rows {
		row := &rows[i]
		finding := alerting.TuningFinding(row.Finding)
		// A rule without a channel may also fire too often, and the row then says both.
		noisy := finding == alerting.FindingNoisy || finding == alerting.FindingFlapping ||
			(finding == alerting.FindingNoChannel && c.policy.FiresTooOften(c.stats[row.RuleID]))
		if !row.Testable || !noisy {
			continue
		}
		if left--; left < 0 {
			return
		}
		rule := byID[row.RuleID]
		crashed, err := c.crashedSince(ctx, row.App)
		if err != nil {
			c.rt.logger.Warn("api: alert tuning: restart history failed", slog.String("rule_id", rule.ID), slog.String("error", err.Error()))
		}
		if err != nil || crashed {
			continue
		}
		series, err := alerting.LoadReplaySeries(ctx, c.rt.telemetry, rule, c.from, c.now)
		if err != nil {
			c.rt.logger.Warn("api: alert tuning: replay failed", slog.String("rule_id", rule.ID), slog.String("error", err.Error()))
			continue
		}
		found, ok := series.Suggest(rule, alerting.SuggestPolicy{
			MaxFirings:   min(c.policy.NoisyFirings()-1, row.Firings/2),
			KeepAfter:    time.Duration(c.rt.runtimeSettings.Int(ctx, runtimesettings.KeyAlertsTuningKeepMinutes)) * time.Minute,
			HighestLimit: c.highestLimit(ctx, rule),
		})
		if !ok {
			continue
		}
		row.Suggestion = &tuningSuggestion{ruleLimitResource: toRuleLimitResource(found.Limit),
			FiringsNow: len(found.Now), FiringsThen: len(found.New), AtLeast: series.Resolution > 0}
		if why, err := c.reader.refusal([]string{row.App}, true, true); err == nil && why == "" {
			row.Actions = append(row.Actions, tuneSetLimit)
		}
	}
}

// highestLimit is the share of the app's own CPU or memory limit a suggestion may reach, zero when it has none.
func (c *tuningCheck) highestLimit(ctx context.Context, rule alerting.Rule) float64 {
	svc := c.services[ruleAppName(rule)]
	if svc == nil || svc.Resources == nil {
		return 0
	}
	share := float64(c.rt.runtimeSettings.Int(ctx, runtimesettings.KeyAlertsTuningLimitPercent)) / 100
	switch rule.Metric {
	case "memory_usage_bytes":
		return float64(svc.Resources.MemoryBytes) * share
	case "cpu_percent":
		// One full CPU is 1e9 nano CPUs and reads as 100 percent.
		return float64(svc.Resources.NanoCPUs) / 1e7 * share
	default:
		return 0
	}
}

type backtestFiring struct {
	At time.Time `json:"at"`
	// Until is unset while it still fired at the end of the period.
	Until *time.Time `json:"until,omitempty"`
	Peak  float64    `json:"peak"`
}

type backtestRun struct {
	ruleLimitResource
	Count   int              `json:"count"`
	Firings []backtestFiring `json:"firings"`
}

type backtestPoint struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

type backtestResource struct {
	RuleID string `json:"rule_id"`
	Days   int    `json:"days"`
	// Testable is false when the rule or its data cannot be replayed; Reason then says why.
	Testable bool   `json:"testable"`
	Reason   string `json:"reason,omitempty"`
	// AtLeast means short peaks may be missing, because older readings are kept as averages.
	AtLeast           bool            `json:"at_least,omitempty"`
	ResolutionSeconds int             `json:"resolution_seconds,omitempty"`
	From              time.Time       `json:"from"`
	To                time.Time       `json:"to"`
	Metric            string          `json:"metric,omitempty"`
	Comparator        string          `json:"comparator,omitempty"`
	Current           *backtestRun    `json:"current,omitempty"`
	Candidate         *backtestRun    `json:"candidate,omitempty"`
	Points            []backtestPoint `json:"points,omitempty"`
}

func toBacktestRun(limit alerting.Limit, firings []alerting.ReplayFiring) *backtestRun {
	out := &backtestRun{ruleLimitResource: toRuleLimitResource(limit), Count: len(firings), Firings: make([]backtestFiring, len(firings))}
	for i, f := range firings {
		out.Firings[i] = backtestFiring{At: f.At.UTC(), Until: f.Until, Peak: f.Peak}
	}
	return out
}

// candidateLimit reads threshold and for from the query, each defaulting to what the rule has now.
func candidateLimit(r *http.Request, now alerting.Limit) (alerting.Limit, error) {
	q, res := r.URL.Query(), toRuleLimitResource(now)
	if raw := q.Get("threshold"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return alerting.Limit{}, errors.New("threshold must be a number")
		}
		res.Threshold = v
	}
	if q.Has("for") {
		res.ForDuration = q.Get("for")
	}
	return res.limit()
}

// handleBacktestAlertRule answers how often a rule would have fired with another limit. It changes nothing.
func (rt *Router) handleBacktestAlertRule(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.alertTuning(w); !ok {
		return
	}
	rule, ok := rt.loadOwnedAlertRule(w, r, "api: backtest alert rule: load rule")
	if !ok {
		return
	}
	days, err := rt.tuningDays(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	candidate, err := candidateLimit(r, alerting.RuleLimit(*rule))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now().UTC()
	res := backtestResource{RuleID: rule.ID, Days: days, From: now.AddDate(0, 0, -days), To: now, Metric: rule.Metric, Comparator: string(rule.Comparator)}
	if !alerting.Replayable(*rule) || rt.telemetry == nil {
		res.Reason = "This rule cannot be tested on past data: its readings are worked out live and not stored."
		writeJSON(w, http.StatusOK, res)
		return
	}
	series, err := alerting.LoadReplaySeries(r.Context(), rt.telemetry, *rule, res.From, res.To)
	if err != nil {
		rt.internalError(w, "api: backtest alert rule", err, slog.String("rule_id", rule.ID))
		return
	}
	if len(series.Points) == 0 {
		res.Reason = fmt.Sprintf("There are no %s readings in the last %d days to test on.", rule.Metric, days)
		writeJSON(w, http.StatusOK, res)
		return
	}
	res.Testable, res.AtLeast, res.ResolutionSeconds = true, series.Resolution > 0, int(series.Resolution/time.Second)
	current := alerting.RuleLimit(*rule)
	res.Current = toBacktestRun(current, series.Replay(*rule, current))
	res.Candidate = toBacktestRun(candidate, series.Replay(*rule, candidate))
	below := rule.Comparator == alerting.LessThan || rule.Comparator == alerting.LessOrEqual
	res.Points = chartPoints(series.Points, below)
	writeJSON(w, http.StatusOK, res)
}

// chartPoints thins a series for the chart, keeping the reading closest to the limit of each step.
func chartPoints(samples []telemetry.Sample, below bool) []backtestPoint {
	step := (len(samples) + maxBacktestPoints - 1) / maxBacktestPoints
	out := make([]backtestPoint, 0, min(len(samples), maxBacktestPoints))
	for i := 0; i < len(samples); i += step {
		best := samples[i]
		for _, s := range samples[i:min(i+step, len(samples))] {
			if (below && s.Value < best.Value) || (!below && s.Value > best.Value) {
				best = s
			}
		}
		out = append(out, backtestPoint{At: best.Timestamp.UTC(), Value: best.Value})
	}
	return out
}

type applyTuningItem struct {
	RuleID string `json:"rule_id"`
	// Action is set_limit, end_mute or remove.
	Action string `json:"action"`
	// Old is the limit the caller was shown. Nothing changes when the rule has another one by now.
	Old *ruleLimitResource `json:"old,omitempty"`
	New *ruleLimitResource `json:"new,omitempty"`
	// SilenceID names the silence end_mute ends.
	SilenceID string `json:"silence_id,omitempty"`
	// ConfirmName must repeat the rule name for remove.
	ConfirmName string `json:"confirm_name,omitempty"`
}

type applyTuningRequest struct {
	Items  []applyTuningItem `json:"items"`
	DryRun bool              `json:"dry_run,omitempty"`
}

type applyTuningResult struct {
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name,omitempty"`
	App      string `json:"app,omitempty"`
	Action   string `json:"action"`
	// Status is applied, would_apply, changed, refused, not_found, invalid or failed.
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// Old and New can be swapped in another request to undo a set_limit.
	Old *ruleLimitResource `json:"old,omitempty"`
	New *ruleLimitResource `json:"new,omitempty"`
}

type applyTuningResponse struct {
	DryRun  bool                `json:"dry_run,omitempty"`
	Applied int                 `json:"applied"`
	Results []applyTuningResult `json:"results"`
}

// handleApplyAlertTuning applies chosen tuning rows and answers per rule. Swapping old and new undoes a limit change.
func (rt *Router) handleApplyAlertTuning(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertTuning(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[applyTuningRequest](w, r, 1<<18)
	if !ok {
		return
	}
	if len(req.Items) == 0 || len(req.Items) > maxTuningItems {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("items must name 1 to %d changes", maxTuningItems))
		return
	}
	reader, err := rt.newMuteReader(r)
	if err != nil {
		rt.internalError(w, "api: apply alert tuning", err)
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	res := applyTuningResponse{DryRun: req.DryRun, Results: make([]applyTuningResult, 0, len(req.Items))}
	for _, item := range req.Items {
		out, err := rt.applyTuningItem(r.Context(), s, reader, item, req.DryRun)
		if err != nil {
			rt.logger.Error("api: apply alert tuning failed", slog.String("rule_id", item.RuleID), slog.String("error", err.Error()))
			out.Status, out.Message = tuneFailed, "This change could not be saved. Try again."
		}
		if out.Status == tuneApplied {
			res.Applied++
		}
		if !req.DryRun {
			rt.auditTuningItem(r, actorType, actorID, actorName, out)
		}
		res.Results = append(res.Results, out)
	}
	writeJSON(w, http.StatusOK, res)
}

// auditTuningItem records one row per rule, pathed at the rule, so a bulk change shows up for each app.
func (rt *Router) auditTuningItem(r *http.Request, actorType, actorID, actorName string, out applyTuningResult) {
	status := http.StatusOK
	switch out.Status {
	case tuneApplied:
	case tuneRefused:
		status = http.StatusForbidden
	case tuneFailed:
		status = http.StatusInternalServerError
	default:
		// Nothing changed and nothing was refused.
		return
	}
	path := "/api/v1/alerts/" + out.RuleID
	if out.App != "" {
		path = "/api/v1/apps/" + out.App + "/alerts/" + out.RuleID
	}
	ir := r.Clone(r.Context())
	ir.URL.Path = path + "/" + out.Action
	rt.recordAudit(context.WithoutCancel(r.Context()), ir, AbilityWrite, actorType, actorID, actorName, status)
}

func (rt *Router) applyTuningItem(ctx context.Context, s alertTuningStore, reader *muteReader, item applyTuningItem, dryRun bool) (applyTuningResult, error) {
	res := applyTuningResult{RuleID: item.RuleID, Action: item.Action, Old: item.Old, New: item.New}
	end := func(status, message string) (applyTuningResult, error) {
		res.Status, res.Message = status, message
		return res, nil
	}
	rule, err := s.GetRule(ctx, item.RuleID)
	if errors.Is(err, alerting.ErrRuleNotFound) {
		return end(tuneNotFound, "This alert rule no longer exists.")
	}
	if err != nil {
		return res, err
	}
	apps, err := reader.ruleApps(ctx, rule)
	if err != nil {
		return res, err
	}
	hidden, err := reader.databaseHidden(rule)
	if err != nil {
		return res, err
	}
	if hidden || !reader.sees(apps, len(apps) > 0) {
		return end(tuneNotFound, "This alert rule no longer exists.")
	}
	res.RuleName, res.App = rule.Name, ruleAppName(*rule)
	why, err := reader.refusal(apps, len(apps) > 0, false)
	if err != nil {
		return res, err
	}
	// Ending a mute is decided by what the silence covers, not by the rule.
	if why != "" && item.Action != tuneEndMute {
		return end(tuneRefused, "You can only change alert rules of apps you can change. Rules for the whole server need the root ability.")
	}
	done := tuneApplied
	if dryRun {
		done = tuneWouldApply
	}
	switch item.Action {
	case tuneSetLimit:
		// A new limit changes when the rule's action runs.
		if why, err := rt.ruleActionRefusal(reader.r, res.App, rule.Action); err != nil {
			return res, err
		} else if why != "" {
			return end(tuneRefused, why)
		}
		return rt.applyRuleLimit(ctx, s, *rule, item, res, done)
	case tuneEndMute:
		return rt.applyEndMute(ctx, reader, item, res, done)
	case tuneRemoveRule:
		// The delete route can hold an agent's request for approval, a bulk change cannot.
		if reader.agent != nil {
			return end(tuneRefused, "Agent tokens remove an alert rule with its own delete command.")
		}
		if item.ConfirmName != rule.Name {
			return end(tuneInvalid, "Repeat the rule name in confirm_name to remove it.")
		}
		if !dryRun {
			if err := s.DeleteRule(ctx, rule.ID); err != nil {
				return res, err
			}
		}
		return end(done, "")
	default:
		return end(tuneInvalid, "action must be set_limit, end_mute or remove.")
	}
}

func (rt *Router) applyRuleLimit(ctx context.Context, s alertTuningStore, rule alerting.Rule, item applyTuningItem, res applyTuningResult, done string) (applyTuningResult, error) {
	if rule.Kind != alerting.KindThreshold || item.Old == nil || item.New == nil {
		res.Status, res.Message = tuneInvalid, "Only a threshold rule has a limit to change, and both old and new are required."
		return res, nil
	}
	was, err := item.Old.limit()
	if err == nil {
		var next alerting.Limit
		if next, err = item.New.limit(); err == nil {
			current := alerting.RuleLimit(rule)
			same := current == was
			if same && done == tuneApplied {
				if same, err = s.SetRuleLimit(ctx, rule.ID, rule.Action, was, next); err != nil {
					return res, err
				}
			}
			if !same {
				shown := toRuleLimitResource(current)
				res.Old = &shown
				res.Status, res.Message = tuneChanged, "This rule was changed since it was shown. Check it again."
				return res, nil
			}
			res.Status = done
			return res, nil
		}
	}
	res.Status, res.Message = tuneInvalid, err.Error()
	return res, nil
}

func (rt *Router) applyEndMute(ctx context.Context, reader *muteReader, item applyTuningItem, res applyTuningResult, done string) (applyTuningResult, error) {
	gone := func() (applyTuningResult, error) {
		res.Status, res.Message = tuneNotFound, "This silence no longer exists."
		return res, nil
	}
	s, err := rt.alertNoise.GetSilence(ctx, item.SilenceID)
	if errors.Is(err, alerting.ErrSilenceNotFound) {
		return gone()
	}
	if err != nil {
		return res, err
	}
	visible, _, change, err := reader.silence(ctx, *s)
	if err != nil {
		return res, err
	}
	now := time.Now()
	switch {
	case !visible:
		return gone()
	case !change:
		res.Status, res.Message = tuneRefused, "You can only end a silence when you can change everything it mutes."
	case s.Status(now) == alerting.SilenceExpired:
		res.Status, res.Message = tuneChanged, "This silence has already ended."
	case silenceBelongsToMaintenance(*s):
		res.Status, res.Message = tuneRefused, "This silence belongs to maintenance and ends with it."
	default:
		res.Status = done
		if done == tuneApplied {
			_, err = rt.alertNoise.ExpireSilence(ctx, s.ID, now)
		}
	}
	return res, err
}
