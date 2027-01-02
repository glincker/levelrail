package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Sections of POST /api/v1/apps/{name}/settings/copy.
const (
	settingsCopyRollout          = "rollout"
	settingsCopyAutoRollback     = "auto_rollback"
	settingsCopySLORollback      = "slo_rollback"
	settingsCopyDeploySafety     = "deploy_safety"
	settingsCopyCancelSuperseded = "cancel_superseded"
	settingsCopyRestartSchedule  = "restart_schedule"
	settingsCopyHealthCheck      = "health_check"
)

const (
	settingsCopySame        = "same"
	settingsCopyWould       = "would_copy"
	settingsCopyCopied      = "copied"
	settingsCopyChanged     = "changed"
	settingsCopySourceEmpty = "source_empty"
	settingsCopyInvalid     = "invalid"
	settingsCopyProtected   = "protected"
	settingsCopyDenied      = "denied"
	settingsCopyNotFound    = "not_found"
	settingsCopyFailed      = "failed"
)

const (
	settingsCopyBodyLimit     = 8 << 20
	settingsCopyMinutesPerDay = 24 * 60
	settingsCopyAuditAction   = "app.settings.copy"
	settingsCopyWarnTogether  = "restart_together"
	settingsCopyWarnPort      = "health_port_differs"
)

var errSettingsCopyUnavailable = errors.New("not available on this control plane")

type settingsCopyTargets struct {
	Names       []string `json:"names,omitempty"`
	Tag         string   `json:"tag,omitempty"`
	Environment string   `json:"environment,omitempty"`
	Project     string   `json:"project,omitempty"`
}

type settingsCopyRequest struct {
	To settingsCopyTargets `json:"to"`
	// Sections defaults to all but restart_schedule and health_check, which must be named.
	Sections []string `json:"sections,omitempty"`
	DryRun   bool     `json:"dry_run,omitempty"`
	// ResetEmpty clears a target section that the source leaves at the instance default.
	ResetEmpty bool `json:"reset_empty,omitempty"`
	// SpreadMinutes moves each target's restart time by a fixed offset below this many minutes.
	SpreadMinutes int `json:"spread_minutes,omitempty"`
	// Expected is the would_copy rows of the preview; anything else is not written.
	Expected []settingsCopyRow `json:"expected,omitempty"`
}

// settingsCopyRow is one app and section. A row without a section is about the whole app.
type settingsCopyRow struct {
	App     string `json:"app"`
	Section string `json:"section,omitempty"`
	Status  string `json:"status"`
	// Before and After are empty when the app inherits the instance default.
	Before  string `json:"before"`
	After   string `json:"after"`
	Message string `json:"message,omitempty"`
	// portDiffers marks a health check row whose app listens on another port than the source.
	portDiffers bool
}

type settingsCopySource struct {
	Section string `json:"section"`
	Value   string `json:"value"`
	// Set is false when the source inherits the instance default.
	Set bool `json:"set"`
}

type settingsCopyWarning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type settingsCopyResponse struct {
	From     string                `json:"from"`
	DryRun   bool                  `json:"dry_run"`
	Sections []settingsCopySource  `json:"sections"`
	Results  []settingsCopyRow     `json:"results"`
	Counts   map[string]int        `json:"counts"`
	Warnings []settingsCopyWarning `json:"warnings"`
}

// settingsCopyValue is one app's own setting; body is what the single-app PUT takes.
type settingsCopyValue struct {
	set  bool
	text string
	body any
}

// settingsCopySection reads one setting and writes it through the single-app handlers,
// so a copied value passes the same validation as one set by hand.
type settingsCopySection struct {
	name, suffix string
	// ability is what the single-app route asks for, deploy when empty.
	ability    string
	read       func(ctx context.Context, svc store.DesiredService) (settingsCopyValue, error)
	check      func(ctx context.Context, svc store.DesiredService, v settingsCopyValue) error
	put, clear http.HandlerFunc
}

func (rt *Router) settingsCopySections() []settingsCopySection {
	// ref: 868cfd94ad26
	return []settingsCopySection{
		{name: settingsCopyRollout, suffix: "rollout", read: rt.readCopyRollout, check: checkCopyRollout, put: rt.handlePutRollout, clear: rt.handleDeleteRollout},
		{name: settingsCopyAutoRollback, suffix: "auto-rollback", read: readCopyAutoRollback, put: rt.handleSetAutoRollback},
		{name: settingsCopySLORollback, suffix: "auto-rollback-slo-burn", read: readCopySLORollback, put: rt.handleSetAutoRollbackSLOBurn},
		{name: settingsCopyDeploySafety, suffix: "deploy-safety", read: rt.readCopyDeploySafety, put: rt.handlePutDeploySafety},
		{name: settingsCopyCancelSuperseded, suffix: "cancel-superseded", read: rt.readCopyCancelSuperseded, put: rt.handleSetCancelSuperseded},
		{name: settingsCopyHealthCheck, suffix: "health", ability: AbilityWrite, read: readCopyHealth, check: checkCopyHealth, put: rt.handleSetAppHealth, clear: rt.handleClearAppHealth},
		{name: settingsCopyRestartSchedule, suffix: "restart-schedule", read: rt.readCopyRestartSchedule, check: rt.checkCopyRestartSchedule, put: rt.handleSetAppRestartSchedule, clear: rt.handleClearAppRestartSchedule},
	}
}

// settingsCopyText renders the fields an app sets itself, in a fixed order.
func settingsCopyText(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	fields := map[string]any{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", err
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if val := fields[k]; val != nil && val != "" {
			parts = append(parts, fmt.Sprintf("%s=%v", k, val))
		}
	}
	return strings.Join(parts, ", "), nil
}

func settingsCopySwitch(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (rt *Router) readCopyRollout(ctx context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	if _, ok := rt.apps.(rolloutPolicyWriter); !ok {
		return settingsCopyValue{}, errSettingsCopyUnavailable
	}
	if _, ok := rt.apps.(application.RolloutPolicySource); !ok {
		return settingsCopyValue{}, errSettingsCopyUnavailable
	}
	p, err := rt.rolloutPolicy(ctx, svc.Name)
	if err != nil {
		return settingsCopyValue{}, err
	}
	text, err := settingsCopyText(p)
	// Every timing field is sent, since an omitted one would keep the target's old value.
	body := rolloutPolicyUpdate{Policy: p, ProgressDeadline: &p.ProgressDeadline, MinReady: &p.MinReady, DrainDelay: &p.DrainDelay}
	return settingsCopyValue{set: text != "", text: text, body: body}, err
}

// checkCopyRollout refuses a minimum the target's replica count can never roll through.
func checkCopyRollout(_ context.Context, svc store.DesiredService, v settingsCopyValue) error {
	upd, ok := v.body.(rolloutPolicyUpdate)
	if !ok || !v.set {
		return nil
	}
	if err := upd.Validate(); err != nil {
		return err
	}
	replicas := max(svc.Replicas, store.DefaultReplicas)
	res := rolloutpolicy.Resolve(upd.Policy, rolloutpolicy.OSEnv, replicas)
	if upd.MinAvailable != "" && (res.MinAvailable > replicas || (res.MinAvailable == replicas && res.MaxSurge == 0)) {
		return fmt.Errorf("min_available %s needs more than the %d replica(s) this app runs, so no rollout could finish", upd.MinAvailable, replicas)
	}
	return nil
}

func readCopyAutoRollback(_ context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	on := svc.AutoRollbackOnCrashloop
	return settingsCopyValue{set: true, text: settingsCopySwitch(on), body: setAutoRollbackRequest{Enabled: on}}, nil
}

func readCopySLORollback(_ context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	mode := svc.AutoRollbackOnSLOBurn
	if mode == "" {
		mode = store.AutoRollbackSLOBurnOff
	}
	return settingsCopyValue{set: true, text: mode, body: setAutoRollbackSLOBurnRequest{Mode: mode}}, nil
}

// readCopyHealth takes the probes and ready budget only: self-heal and compose restart stay the target's own.
func readCopyHealth(_ context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	h := store.ServiceHealth{}
	if c := svc.Health; c != nil {
		h = store.ServiceHealth{Readiness: c.Readiness, Liveness: c.Liveness, Startup: c.Startup, ReadyTimeout: c.ReadyTimeout}
	}
	var parts []string
	for _, p := range []struct {
		name  string
		probe *store.ServiceProbe
	}{{"readiness", h.Readiness}, {"liveness", h.Liveness}, {"startup", h.Startup}} {
		if p.probe != nil {
			parts = append(parts, p.name+": "+settingsCopyProbeText(*p.probe))
		}
	}
	if h.ReadyTimeout != 0 {
		parts = append(parts, "ready_timeout="+h.ReadyTimeout.String())
	}
	return settingsCopyValue{set: len(parts) > 0, text: strings.Join(parts, "; "), body: h}, nil
}

// settingsCopyProbeText lists every field of a probe, so two equal texts mean two equal probes.
func settingsCopyProbeText(p store.ServiceProbe) string {
	parts := []string{p.Kind()}
	add := func(set bool, key string, v any) {
		if set {
			parts = append(parts, fmt.Sprintf("%s=%v", key, v))
		}
	}
	add(p.Port != 0, "port", p.Port)
	add(p.Path != "", "path", p.Path)
	add(p.Scheme != "", "scheme", p.Scheme)
	add(p.Host != "", "host", p.Host)
	add(len(p.Headers) > 0, "headers", p.Headers)
	add(p.TLSSkipVerify, "tls_skip_verify", true)
	if p.FollowRedirects != nil {
		add(true, "follow_redirects", *p.FollowRedirects)
	}
	add(p.ExpectedStatus != "", "expected_status", p.ExpectedStatus)
	add(len(p.Exec) > 0, "exec", fmt.Sprintf("%q", p.Exec))
	add(p.Interval != 0, "interval", p.Interval)
	add(p.Timeout != 0, "timeout", p.Timeout)
	add(p.Failures != 0, "failures", p.Failures)
	add(p.Platform, "platform", true)
	return strings.Join(parts, " ")
}

func checkCopyHealth(_ context.Context, _ store.DesiredService, v settingsCopyValue) error {
	h, ok := v.body.(store.ServiceHealth)
	if !ok || !v.set {
		return nil
	}
	return validateHealth(&h)
}

// settingsCopyUsesPort is true when any probe connects to the app's port rather than running a command.
func settingsCopyUsesPort(v settingsCopyValue) bool {
	h, ok := v.body.(store.ServiceHealth)
	if !ok {
		return false
	}
	for _, p := range []*store.ServiceProbe{h.Readiness, h.Liveness, h.Startup} {
		if p != nil && p.Kind() != store.ProbeKindExec {
			return true
		}
	}
	return false
}

func (rt *Router) readCopyDeploySafety(ctx context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	if rt.deployGate == nil {
		return settingsCopyValue{}, errSettingsCopyUnavailable
	}
	s, err := rt.deployGate.GetDeploySafetySettings(ctx, svc.Name)
	if err != nil {
		return settingsCopyValue{}, err
	}
	// Overrides only: an inherited field stays null, so the target keeps following the default.
	own := toOverrides(s)
	text, err := settingsCopyText(own)
	return settingsCopyValue{set: text != "", text: text, body: own}, err
}

func (rt *Router) readCopyCancelSuperseded(ctx context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	if rt.deploySafety == nil {
		return settingsCopyValue{}, errSettingsCopyUnavailable
	}
	on, err := rt.deploySafety.GetServiceCancelSuperseded(ctx, svc.Name)
	return settingsCopyValue{set: true, text: settingsCopySwitch(on), body: cancelSupersededResource{Enabled: on}}, err
}

func (rt *Router) readCopyRestartSchedule(ctx context.Context, svc store.DesiredService) (settingsCopyValue, error) {
	st, ok := rt.apps.(appRestartScheduleStore)
	if !ok {
		return settingsCopyValue{}, errSettingsCopyUnavailable
	}
	s, err := st.GetAppRestartSchedule(ctx, svc.Name, store.AppScheduleActionRestart)
	if err != nil || s == nil || s.Incarnation != svc.Incarnation {
		return settingsCopyValue{}, err
	}
	return settingsCopyScheduleValue(s.Schedule, s.Timezone), nil
}

func settingsCopyScheduleValue(expr, tz string) settingsCopyValue {
	return settingsCopyValue{set: true, text: expr + " " + tz,
		body: setAppRestartScheduleRequest{Schedule: expr, Timezone: tz, Action: store.AppScheduleActionRestart}}
}

func (rt *Router) checkCopyRestartSchedule(ctx context.Context, _ store.DesiredService, v settingsCopyValue) error {
	req, ok := v.body.(setAppRestartScheduleRequest)
	if !ok || !v.set {
		return nil
	}
	loc, err := time.LoadLocation(req.Timezone)
	if err != nil {
		return fmt.Errorf("timezone %q is not known here", req.Timezone)
	}
	floor := rt.restartDuration(ctx, KeyRestartScheduleMinInterval, restartMinIntervalBounds)
	_, err = parseRestartSchedule(req.Schedule, loc, time.Now().UTC(), floor)
	return err
}

// spreadRestartSchedule moves a fixed restart time by an offset taken from the app's name,
// so a second run gives the same answer. ok is false when the time cannot be moved safely.
func spreadRestartSchedule(expr, app string, window int) (shifted string, ok bool) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return "", false
	}
	minute, err := strconv.Atoi(f[0])
	if err != nil {
		return "", false
	}
	offset := 0
	for _, b := range []byte(app) {
		offset = (offset*31 + int(b)) % window
	}
	minute += offset
	if minute >= 60 {
		hour, err := strconv.Atoi(f[1])
		if err != nil {
			return "", false
		}
		hour += minute / 60
		if hour >= 24 && (f[2] != "*" || f[3] != "*" || f[4] != "*") {
			return "", false // past midnight would be another day
		}
		f[1] = strconv.Itoa(hour % 24)
	}
	f[0] = strconv.Itoa(minute % 60)
	return strings.Join(f, " "), true
}

// handleCopyAppSettings copies chosen deploy settings of one app to other apps, with a preview first.
// Only the source's own values are copied, no app is restarted or deployed, and each target is
// authorized, checked and written on its own.
func (rt *Router) handleCopyAppSettings(w http.ResponseWriter, r *http.Request) {
	ctx, from := r.Context(), r.PathValue("name")
	// The route asks for deploy on the source; reading its settings is checked on its own here.
	if !rt.authorizeRefs(w, r, AbilityRead, refDenial{http.StatusForbidden, "needs " + AbilityRead + " on the source app"}, appRef(from)) {
		return
	}
	req, ok := decodeJSON[settingsCopyRequest](w, r, settingsCopyBodyLimit)
	if !ok {
		return
	}
	sections, err := rt.pickSettingsCopySections(req.Sections)
	if err == nil {
		err = req.validate()
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	src, err := rt.apps.GetDesiredService(ctx, from)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: copy settings: load source failed", err, slog.String("name", from))
		return
	}
	run := settingsCopyRun{req: req, sourcePort: src.Port, expected: map[[2]string]settingsCopyRow{}}
	for _, e := range req.Expected {
		run.expected[[2]string{e.App, e.Section}] = e
	}
	resp := settingsCopyResponse{From: src.Name, DryRun: req.DryRun, Sections: []settingsCopySource{}, Results: []settingsCopyRow{}, Counts: map[string]int{}, Warnings: []settingsCopyWarning{}}
	for _, sec := range sections {
		v, err := sec.read(ctx, *src)
		if errors.Is(err, errSettingsCopyUnavailable) {
			if len(req.Sections) == 0 {
				continue
			}
			writeError(w, http.StatusNotImplemented, sec.name+" is not available on this control plane")
			return
		}
		if err != nil {
			rt.internalError(w, "api: copy settings: read source failed", err, slog.String("name", from), slog.String("section", sec.name))
			return
		}
		run.sections, run.values = append(run.sections, sec), append(run.values, v)
		resp.Sections = append(resp.Sections, settingsCopySource{Section: sec.name, Value: v.text, Set: v.set})
	}

	if run.actor, err = rt.requestSleepActor(r); err != nil {
		rt.internalError(w, "api: copy settings: resolve caller failed", err, slog.String("name", from))
		return
	}
	run.clearRefusal = rt.settingsCopyClearRefusal(ctx, run)
	targets, err := rt.settingsCopyTargets(ctx, src.Name, &run)
	if err != nil {
		rt.internalError(w, "api: copy settings: resolve targets failed", err, slog.String("name", from))
		return
	}
	if len(targets) == 0 {
		writeError(w, http.StatusBadRequest, "no target apps besides the source: set to.names, to.tag, to.environment or to.project")
		return
	}
	if maxN := rt.bulkLimit(ctx, runtimesettings.KeyBulkMaxApps); len(targets) > maxN {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many apps (%d, max %d)", len(targets), maxN))
		return
	}
	for _, name := range targets {
		resp.Results = append(resp.Results, rt.copySettingsToApp(r, src.Name, name, run)...)
	}
	for _, row := range resp.Results {
		resp.Counts[row.Status]++
	}
	resp.Warnings = append(resp.Warnings, settingsCopyWarnings(resp)...)
	writeJSON(w, http.StatusMultiStatus, resp)
}

func (req settingsCopyRequest) validate() error {
	filtered := req.To.Tag != "" || req.To.Environment != "" || req.To.Project != ""
	switch {
	case len(req.To.Names) > 0 && filtered:
		return errors.New("set either to.names or a tag, environment or project, not both")
	case len(req.To.Names) == 0 && !filtered:
		return errors.New("no target apps: set to.names, to.tag, to.environment or to.project")
	case req.SpreadMinutes < 0 || req.SpreadMinutes >= settingsCopyMinutesPerDay:
		return fmt.Errorf("spread_minutes must be between 0 and %d", settingsCopyMinutesPerDay-1)
	case !req.DryRun && len(req.Expected) == 0:
		return errors.New("run with dry_run first, then send its would_copy rows as expected")
	}
	return nil
}

func (rt *Router) pickSettingsCopySections(names []string) ([]settingsCopySection, error) {
	all := rt.settingsCopySections()
	if len(names) == 0 {
		return slices.DeleteFunc(all, func(s settingsCopySection) bool {
			return s.name == settingsCopyRestartSchedule || s.name == settingsCopyHealthCheck
		}), nil
	}
	known := make([]string, 0, len(all))
	for _, s := range all {
		known = append(known, s.name)
	}
	for _, n := range names {
		if !slices.Contains(known, n) {
			return nil, fmt.Errorf("sections takes %s", strings.Join(known, ", "))
		}
	}
	return slices.DeleteFunc(all, func(s settingsCopySection) bool { return !slices.Contains(names, s.name) }), nil
}

type settingsCopyRun struct {
	req      settingsCopyRequest
	actor    sleepActor
	sections []settingsCopySection
	values   []settingsCopyValue
	expected map[[2]string]settingsCopyRow
	// clearRefusal says why this caller may not clear a setting, empty when it may.
	clearRefusal string
	sourcePort   int
}

// settingsCopyClearRefusal refuses clears by an agent whose destructive actions wait for approval,
// since a copy cannot be held per app. An unreadable setting refuses too.
func (rt *Router) settingsCopyClearRefusal(ctx context.Context, run settingsCopyRun) string {
	if !run.req.ResetEmpty || run.actor.refusal == nil || rt.runtimeSettings == nil {
		return ""
	}
	on, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentDestructiveApproval)
	if err != nil {
		rt.logger.Error("api: copy settings: read agent approval setting failed", slog.String("error", err.Error()))
		return "could not check whether an agent may clear this setting, so it is refused"
	}
	if on == "true" {
		return "clearing this setting needs a person's approval: clear it on the app itself"
	}
	return ""
}

// settingsCopyTargets resolves the target names without the source. An app a filter selects
// but the caller cannot see is left out, so its name and number never show.
func (rt *Router) settingsCopyTargets(ctx context.Context, from string, run *settingsCopyRun) ([]string, error) {
	to := run.req.To
	names, err := rt.resolveBulkTargets(ctx, bulkAppsRequest{Names: to.Names, Tag: to.Tag, Environment: to.Environment, Project: to.Project})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n == from {
			continue
		}
		if len(to.Names) == 0 {
			it := sleepBulkItem{Kind: bulkKindApp, Name: n}
			if _, err := rt.authorizeItemRoute(ctx, run.actor, AbilityDeploy, "PUT /api/v1/apps/{name}/rollout", &it); err != nil {
				return nil, err
			}
			if it.Status == bulkNotFound {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}

// copySettingsToApp plans, and unless it is a dry run writes, every section for one target.
func (rt *Router) copySettingsToApp(r *http.Request, from, name string, run settingsCopyRun) []settingsCopyRow {
	ctx := r.Context()
	svc, refused := rt.settingsCopyTarget(ctx, name, run)
	if refused != nil {
		return []settingsCopyRow{*refused}
	}
	rows := make([]settingsCopyRow, 0, len(run.sections))
	var copied []string
	for i, sec := range run.sections {
		row, want := rt.planSettingsCopy(ctx, sec, run.values[i], *svc, run)
		if row.Status == settingsCopyWould && !run.req.DryRun {
			row = rt.applySettingsCopy(r, sec, want, row, run)
		}
		if row.Status == settingsCopyCopied {
			copied = append(copied, sec.name)
		}
		rows = append(rows, row)
	}
	if len(copied) > 0 {
		rt.recordSettingsCopy(r, from, name, copied)
	}
	return rows
}

// settingsCopyTarget loads a target the caller may change, or returns the one row that says why not.
func (rt *Router) settingsCopyTarget(ctx context.Context, name string, run settingsCopyRun) (*store.DesiredService, *settingsCopyRow) {
	refuse := func(status, msg string) *settingsCopyRow {
		return &settingsCopyRow{App: name, Status: status, Message: msg}
	}
	fail := func(what string, err error) *settingsCopyRow {
		rt.logger.Error("api: copy settings: "+what+" failed", slog.String("error", err.Error()), slog.String("name", name))
		return refuse(settingsCopyFailed, what+" failed, nothing was changed")
	}
	it := sleepBulkItem{Kind: bulkKindApp, Name: name}
	for _, sec := range run.sections {
		ability := sec.ability
		if ability == "" {
			ability = AbilityDeploy
		}
		ok, err := rt.authorizeItemRoute(ctx, run.actor, ability, "PUT /api/v1/apps/{name}/"+sec.suffix, &it)
		if err != nil {
			return nil, fail("access check", err)
		}
		if !ok && it.Status == bulkNotFound {
			return nil, refuse(settingsCopyNotFound, "app not found")
		}
		if !ok {
			return nil, refuse(settingsCopyDenied, it.Reasons[0].Detail)
		}
	}
	// The preview shows current values, so deploy without read is not enough.
	if may, err := run.actor.allowed(ctx, AbilityRead, appRef(name)); err != nil {
		return nil, fail("access check", err)
	} else if !may {
		return nil, refuse(settingsCopyDenied, "needs "+AbilityRead+" on this app")
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, refuse(settingsCopyNotFound, "app not found")
	}
	if err != nil {
		return nil, fail("load app", err)
	}
	if st, ok := rt.apps.(appProtectionStore); ok {
		if p, err := st.GetAppProtection(ctx, name); err != nil {
			return nil, fail("protection check", err)
		} else if p != nil {
			return nil, refuse(settingsCopyProtected, "app is protected: "+p.Reason)
		}
	}
	if env, held, err := rt.protectedEnvironmentOf(ctx, name); err != nil {
		return nil, fail("environment check", err)
	} else if held && env.Protected {
		return nil, refuse(settingsCopyProtected, "app is in a protected environment: change it on its own page")
	} else if held {
		return nil, refuse(settingsCopyProtected, "deploys to this app's production environment need approval: change it on its own page")
	}
	return svc, nil
}

func (rt *Router) planSettingsCopy(ctx context.Context, sec settingsCopySection, want settingsCopyValue, svc store.DesiredService, run settingsCopyRun) (settingsCopyRow, settingsCopyValue) {
	req := run.req
	row := settingsCopyRow{App: svc.Name, Section: sec.name}
	before, err := sec.read(ctx, svc)
	if err != nil {
		rt.logger.Error("api: copy settings: read target failed", slog.String("error", err.Error()), slog.String("name", svc.Name), slog.String("section", sec.name))
		row.Status, row.Message = settingsCopyFailed, "could not read the current value"
		return row, want
	}
	row.Before, row.After = before.text, before.text
	if !want.set && !req.ResetEmpty {
		row.Status, row.Message = settingsCopySourceEmpty, "the source app uses the default here, so nothing is copied"
		return row, want
	}
	if sched, ok := want.body.(setAppRestartScheduleRequest); ok && want.set && req.SpreadMinutes > 0 {
		expr, ok := spreadRestartSchedule(sched.Schedule, svc.Name, req.SpreadMinutes)
		if !ok {
			row.Status, row.Message = settingsCopyInvalid, "this schedule has no single time of day that can be moved: copy it without spreading"
			return row, want
		}
		want = settingsCopyScheduleValue(expr, sched.Timezone)
	}
	row.After = want.text
	if before.set == want.set && before.text == want.text {
		row.Status = settingsCopySame
		return row, want
	}
	if !want.set && run.clearRefusal != "" {
		row.Status, row.Message = settingsCopyDenied, run.clearRefusal
		return row, want
	}
	if sec.check != nil {
		if err := sec.check(ctx, svc, want); err != nil {
			row.Status, row.Message = settingsCopyInvalid, err.Error()
			return row, want
		}
	}
	row.Status = settingsCopyWould
	if sec.name == settingsCopyHealthCheck && svc.Port != run.sourcePort && settingsCopyUsesPort(want) {
		row.portDiffers = true
		row.Message = fmt.Sprintf("this app listens on port %d, the source on %d: check that the probe still answers", svc.Port, run.sourcePort)
	}
	return row, want
}

// applySettingsCopy writes one planned row, but only when it still equals what the preview showed.
func (rt *Router) applySettingsCopy(r *http.Request, sec settingsCopySection, want settingsCopyValue, row settingsCopyRow, run settingsCopyRun) settingsCopyRow {
	shown, ok := run.expected[[2]string{row.App, row.Section}]
	switch {
	case !ok:
		row.Status, row.Message = settingsCopyChanged, "not in the preview: preview again"
		return row
	case shown.Before != row.Before:
		row.Status, row.Message = settingsCopyChanged, "this app changed since the preview: preview again"
		return row
	case shown.After != row.After:
		row.Status, row.Message = settingsCopyChanged, "the source app changed since the preview: preview again"
		return row
	}
	// Read again right before the write, so a change made meanwhile is kept.
	now, err := rt.readSettingsCopyNow(r.Context(), sec, row.App)
	if err != nil {
		rt.logger.Error("api: copy settings: re-read target failed", slog.String("error", err.Error()), slog.String("name", row.App), slog.String("section", sec.name))
		row.Status, row.Message = settingsCopyFailed, "could not read the current value"
		return row
	}
	if now.text != row.Before {
		row.Status, row.Message = settingsCopyChanged, "this app changed since the preview: preview again"
		return row
	}
	method, handler := http.MethodPut, sec.put
	if !want.set && sec.clear != nil {
		method, handler = http.MethodDelete, sec.clear
	}
	if err := replaySettingsWrite(r, handler, method, row.App, sec.suffix, want.body); err != nil {
		rt.logger.Warn("api: copy settings: write failed", slog.String("error", err.Error()), slog.String("name", row.App), slog.String("section", sec.name))
		row.Status, row.Message = settingsCopyFailed, err.Error()
		return row
	}
	row.Status = settingsCopyCopied
	return row
}

func (rt *Router) readSettingsCopyNow(ctx context.Context, sec settingsCopySection, app string) (settingsCopyValue, error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return settingsCopyValue{}, err
	}
	return sec.read(ctx, *svc)
}

// replaySettingsWrite sends one value through the single-app handler as the same caller.
func replaySettingsWrite(r *http.Request, h http.HandlerFunc, method, app, suffix string, body any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return errors.New("could not encode the value")
	}
	req := r.Clone(r.Context())
	req.Method = method
	req.URL = &url.URL{Path: "/api/v1/apps/" + app + "/" + suffix}
	req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	req.SetPathValue("name", app)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code < http.StatusMultipleChoices {
		return nil
	}
	var refused struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &refused) != nil || refused.Error == "" {
		return fmt.Errorf("the change was refused with status %d", rec.Code)
	}
	return errors.New(refused.Error)
}

// recordSettingsCopy writes one audit entry per changed app. The app's own timeline does not
// name the source, which its readers may not be allowed to see.
func (rt *Router) recordSettingsCopy(r *http.Request, from, app string, sections []string) {
	a := rt.accessActor(r)
	detail, err := json.Marshal(map[string]any{"app": app, "from": from, "sections": sections})
	if err != nil {
		rt.logger.Warn("api: copy settings: encode audit failed", slog.String("error", err.Error()), slog.String("name", app))
	}
	entry := store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: http.MethodPost, Path: "/api/v1/apps/" + app + "/settings/copy", StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: settingsCopyAuditAction, Detail: string(detail),
	}
	if err := rt.saveAuditEntryErr(r.Context(), entry); err != nil {
		rt.logger.Warn("api: copy settings: save audit failed", slog.String("error", err.Error()), slog.String("name", app))
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: app, Kind: store.AppEventConfigChange, Title: keysTitle("Deploy settings copied from another app", sections)})
}

// settingsCopyWarnings says when a health check meets another port, or a copied schedule restarts apps together.
func settingsCopyWarnings(resp settingsCopyResponse) []settingsCopyWarning {
	var out []settingsCopyWarning
	differ := 0
	for _, row := range resp.Results {
		if row.portDiffers {
			differ++
		}
	}
	if differ > 0 {
		out = append(out, settingsCopyWarning{Code: settingsCopyWarnPort, Count: differ,
			Message: fmt.Sprintf("%d apps listen on another port than the source: check their health check", differ)})
	}
	for _, s := range resp.Sections {
		if s.Section != settingsCopyRestartSchedule || !s.Set {
			continue
		}
		together := 1 // the source itself
		for _, row := range resp.Results {
			if row.Section == s.Section && row.After == s.Value && slices.Contains([]string{settingsCopyWould, settingsCopyCopied, settingsCopySame}, row.Status) {
				together++
			}
		}
		if together > 1 {
			return append(out, settingsCopyWarning{Code: settingsCopyWarnTogether, Count: together,
				Message: fmt.Sprintf("%d apps will restart at the same time (%s): set spread_minutes to spread them", together, s.Value)})
		}
	}
	return out
}
