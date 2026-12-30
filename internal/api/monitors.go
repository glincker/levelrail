package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

// MonitorService is the engine the monitor routes drive. A nil service means the feature is off.
type MonitorService interface {
	Create(ctx context.Context, in monitor.CreateInput) (monitor.Monitor, error)
	Test(ctx context.Context, in monitor.CreateInput) (monitor.TestResult, error)
	List(ctx context.Context) ([]monitor.Monitor, error)
	Get(ctx context.Context, id string) (monitor.Monitor, error)
	Update(ctx context.Context, id string, edit func(cur monitor.Monitor) (monitor.CreateInput, error)) (monitor.Monitor, error)
	Delete(ctx context.Context, id string) error
	SetStatusLink(ctx context.Context, id string, l monitor.StatusLink) (monitor.Monitor, error)
	SetEnabled(ctx context.Context, id string, enabled bool) (monitor.Monitor, error)
	State(id string) string
	Status(id string) monitor.Status
	Results(ctx context.Context, id string, window time.Duration, limit int) (monitor.History, error)
}

// SetMonitors enables the monitor routes, or disables them again with nil, so the engine can be
// started and stopped from a runtime setting. Without a service they answer 404.
func (rt *Router) SetMonitors(s MonitorService) {
	rt.monitorsMu.Lock()
	rt.monitors = s
	rt.monitorsMu.Unlock()
}

// monitorSvc returns the current service or nil; handlers take one snapshot per request.
func (rt *Router) monitorSvc() MonitorService {
	rt.monitorsMu.RLock()
	defer rt.monitorsMu.RUnlock()
	return rt.monitors
}

func monitorsResource(*http.Request) string { return "monitors" }

func (rt *Router) monitorsReady(w http.ResponseWriter) MonitorService {
	svc := rt.monitorSvc()
	if svc == nil {
		writeError(w, http.StatusNotFound, "not found")
	}
	return svc
}

type monitorRequest struct {
	Name            string                `json:"name"`
	Kind            string                `json:"kind"`
	IntervalSeconds int                   `json:"interval_seconds"`
	TimeoutMS       int                   `json:"timeout_ms"`
	Enabled         *bool                 `json:"enabled"`
	URL             string                `json:"url"`
	Method          string                `json:"method"`
	Headers         map[string]string     `json:"headers"`
	Expect          []monitor.StatusRange `json:"expect"`
	Contains        string                `json:"contains"`
	FollowRedirects bool                  `json:"follow_redirects"`
	Host            string                `json:"host"`
	Port            int                   `json:"port"`
	// StatusLink opts in to a status page incident while the monitor is confirmed down.
	StatusLink          bool `json:"status_link"`
	LinkConfirmFailures int  `json:"link_confirm_failures"`
	LinkRecoverySeconds int  `json:"link_recovery_seconds"`
	// GraceSeconds is the heartbeat grace period; WarnDays and CritDays override the TLS thresholds.
	GraceSeconds int `json:"grace_seconds"`
	// SDKCheckIns lets the app's DSN key post Sentry cron check-ins; off by default.
	SDKCheckIns bool `json:"sdk_check_ins"`
	WarnDays    int  `json:"warn_days"`
	CritDays    int  `json:"crit_days"`
	// NodeID runs the probe from that node instead of the control plane.
	NodeID string `json:"node_id"`
	// Locations lists vantage points: "cp" and node ids. Naming a node needs the root ability on it.
	Locations []string `json:"locations"`
	// JSON and ResponseHeaders are reply checks of an http monitor.
	JSON            []monitor.JSONCheck   `json:"json"`
	ResponseHeaders []monitor.HeaderCheck `json:"response_headers"`
	// Steps defines an api monitor.
	Steps []monitorStepRequest `json:"steps"`
}

// monitorStepRequest is one api monitor step. Headers and body are write only.
type monitorStepRequest struct {
	monitor.Step
	Headers map[string]string `json:"headers"`
	Body    *string           `json:"body"`
}

func toMonitorSteps(in []monitorStepRequest) ([]monitor.Step, []monitor.StepValues) {
	steps, values := make([]monitor.Step, len(in)), make([]monitor.StepValues, len(in))
	for i, s := range in {
		steps[i], values[i] = s.Step, monitor.StepValues{Headers: s.Headers, Body: s.Body}
	}
	return steps, values
}

// monitorLinkRequest is the PATCH body. Absent fields are left unchanged and the kind cannot change.
type monitorLinkRequest struct {
	monitorDefinitionPatch
	StatusLink          *bool `json:"status_link"`
	LinkConfirmFailures int   `json:"link_confirm_failures"`
	LinkRecoverySeconds int   `json:"link_recovery_seconds"`
	Enabled             *bool `json:"enabled"`
}

// monitorDefinitionPatch holds the editable parts of a definition.
type monitorDefinitionPatch struct {
	Name            *string `json:"name,omitempty"`
	Kind            *string `json:"kind,omitempty"`
	IntervalSeconds *int    `json:"interval_seconds,omitempty"`
	TimeoutMS       *int    `json:"timeout_ms,omitempty"`
	URL             *string `json:"url,omitempty"`
	Method          *string `json:"method,omitempty"`
	// Headers replaces every stored header; absent keeps them. A url on another origin needs them sent again.
	Headers         *map[string]string     `json:"headers,omitempty"`
	Expect          *[]monitor.StatusRange `json:"expect,omitempty"`
	Contains        *string                `json:"contains,omitempty"`
	FollowRedirects *bool                  `json:"follow_redirects,omitempty"`
	Host            *string                `json:"host,omitempty"`
	Port            *int                   `json:"port,omitempty"`
	GraceSeconds    *int                   `json:"grace_seconds,omitempty"`
	SDKCheckIns     *bool                  `json:"sdk_check_ins,omitempty"`
	WarnDays        *int                   `json:"warn_days,omitempty"`
	CritDays        *int                   `json:"crit_days,omitempty"`
	NodeID          *string                `json:"node_id,omitempty"`
	Locations       *[]string              `json:"locations,omitempty"`
	// JSON and ResponseHeaders replace the stored reply checks; an empty list clears them.
	JSON            *[]monitor.JSONCheck   `json:"json,omitempty"`
	ResponseHeaders *[]monitor.HeaderCheck `json:"response_headers,omitempty"`
	// Steps replaces every step; a step without headers or body keeps those of the same named step.
	Steps *[]monitorStepRequest `json:"steps,omitempty"`
}

func patchField[T any](dst, src *T) {
	if src != nil {
		*dst = *src
	}
}

// apply returns m with the sent fields replaced.
func (p monitorDefinitionPatch) apply(m monitor.Monitor) monitor.Monitor {
	patchField(&m.Name, p.Name)
	patchField(&m.Kind, p.Kind)
	if p.IntervalSeconds != nil {
		m.Interval = time.Duration(*p.IntervalSeconds) * time.Second
	}
	if p.TimeoutMS != nil {
		m.Timeout = time.Duration(*p.TimeoutMS) * time.Millisecond
	}
	patchField(&m.Spec.URL, p.URL)
	patchField(&m.Spec.Method, p.Method)
	patchField(&m.Spec.Expect, p.Expect)
	patchField(&m.Spec.Contains, p.Contains)
	patchField(&m.Spec.JSON, p.JSON)
	patchField(&m.Spec.ResponseHeaders, p.ResponseHeaders)
	patchField(&m.Spec.FollowRedirects, p.FollowRedirects)
	patchField(&m.Spec.Host, p.Host)
	patchField(&m.Spec.Port, p.Port)
	patchField(&m.Spec.GraceSeconds, p.GraceSeconds)
	patchField(&m.Spec.SDKCheckIns, p.SDKCheckIns)
	patchField(&m.Spec.WarnDays, p.WarnDays)
	patchField(&m.Spec.CritDays, p.CritDays)
	if p.NodeID != nil || p.Locations != nil {
		// Each one can name the vantage point, so the stored value of the other must not survive.
		m.Spec.NodeID, m.Spec.Locations = "", nil
		patchField(&m.Spec.NodeID, p.NodeID)
		patchField(&m.Spec.Locations, p.Locations)
	}
	return m
}

// monitorResource never carries header values, only their names.
type monitorResource struct {
	ID                  string                `json:"id"`
	Name                string                `json:"name"`
	Kind                string                `json:"kind"`
	IntervalSeconds     int                   `json:"interval_seconds"`
	TimeoutMS           int                   `json:"timeout_ms"`
	Enabled             bool                  `json:"enabled"`
	URL                 string                `json:"url,omitempty"`
	Method              string                `json:"method,omitempty"`
	HeaderNames         []string              `json:"header_names,omitempty"`
	Expect              []monitor.StatusRange `json:"expect,omitempty"`
	Contains            string                `json:"contains,omitempty"`
	FollowRedirects     bool                  `json:"follow_redirects,omitempty"`
	Host                string                `json:"host,omitempty"`
	Port                int                   `json:"port,omitempty"`
	StatusLink          bool                  `json:"status_link,omitempty"`
	LinkConfirmFailures int                   `json:"link_confirm_failures,omitempty"`
	LinkRecoverySeconds int                   `json:"link_recovery_seconds,omitempty"`
	GraceSeconds        int                   `json:"grace_seconds,omitempty"`
	SDKCheckIns         bool                  `json:"sdk_check_ins,omitempty"`
	WarnDays            int                   `json:"warn_days,omitempty"`
	CritDays            int                   `json:"crit_days,omitempty"`
	NodeID              string                `json:"node_id,omitempty"`
	Locations           []string              `json:"locations,omitempty"`
	Steps               []monitor.Step        `json:"steps,omitempty"`
	JSON                []monitor.JSONCheck   `json:"json,omitempty"`
	ResponseHeaders     []monitor.HeaderCheck `json:"response_headers,omitempty"`
	// PingPath is the public heartbeat path including its secret; only create and rotate return it, once.
	PingPath  string    `json:"ping_path,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// State fields are empty before the first probe and always absent for create responses.
	State         string `json:"state,omitempty"`
	FailStreak    int    `json:"consecutive_failures,omitempty"`
	SuccessStreak int    `json:"consecutive_successes,omitempty"`
}

func toMonitorResource(m monitor.Monitor) monitorResource {
	return monitorResource{ID: m.ID, Name: m.Name, Kind: m.Kind, IntervalSeconds: int(m.Interval / time.Second),
		TimeoutMS: int(m.Timeout / time.Millisecond), Enabled: m.Enabled, URL: m.Spec.URL, Method: m.Spec.Method,
		HeaderNames: m.Spec.HeaderNames, Expect: m.Spec.Expect, Contains: m.Spec.Contains,
		FollowRedirects: m.Spec.FollowRedirects, Host: m.Spec.Host, Port: m.Spec.Port, StatusLink: m.Spec.StatusLink,
		LinkConfirmFailures: m.Spec.LinkConfirmFailures, LinkRecoverySeconds: m.Spec.LinkRecoverySeconds, GraceSeconds: m.Spec.GraceSeconds,
		SDKCheckIns: m.Spec.SDKCheckIns,
		WarnDays:    m.Spec.WarnDays, CritDays: m.Spec.CritDays, NodeID: m.Spec.NodeID, Locations: m.Spec.Locations, PingPath: pingPath(m), CreatedAt: m.CreatedAt,
		Steps: m.Spec.Steps, JSON: m.Spec.JSON, ResponseHeaders: m.Spec.ResponseHeaders}
}

func pingPath(m monitor.Monitor) string {
	if m.PingToken == "" {
		return ""
	}
	return monitor.PingPath(m.PingToken)
}

type monitorResultResource struct {
	At        int64  `json:"at"`
	OK        bool   `json:"ok"`
	LatencyMS int    `json:"latency_ms"`
	Code      int    `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type monitorLocationResource struct {
	At        int64  `json:"at"`
	Location  string `json:"location"`
	Status    string `json:"status"`
	LatencyMS int    `json:"latency_ms"`
	Code      int    `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type monitorRollupResource struct {
	Bucket       int64 `json:"bucket"`
	Total        int   `json:"total"`
	Failed       int   `json:"failed"`
	AvgLatencyMS int   `json:"avg_latency_ms"`
	MaxLatencyMS int   `json:"max_latency_ms"`
}

type monitorResultsResponse struct {
	MonitorID string                  `json:"monitor_id"`
	Raw       []monitorResultResource `json:"raw"`
	Rollup    []monitorRollupResource `json:"rollup"`
	// Locations holds per vantage point outcomes of monitors that run from nodes, newest first.
	Locations []monitorLocationResource `json:"locations,omitempty"`
}

func (rt *Router) monitorError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, monitor.ErrNotFound):
		writeError(w, http.StatusNotFound, "monitor not found")
	case errors.Is(err, monitor.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "monitor: invalid: "))
	case errors.Is(err, monitor.ErrLimit):
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), "monitor: limit reached: "))
	default:
		rt.internalError(w, "api: "+op+" failed", err)
	}
}

func (rt *Router) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	svc := rt.monitorsReady(w)
	if svc == nil {
		return
	}
	list, err := svc.List(r.Context())
	if err != nil {
		rt.monitorError(w, "list monitors", err)
		return
	}
	out := make([]monitorResource, 0, len(list))
	for _, m := range list {
		res := toMonitorResource(m)
		st := svc.Status(m.ID)
		res.State, res.FailStreak, res.SuccessStreak = st.State, st.FailStreak, st.SuccessStreak
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// monitorInput decodes a create body and authorizes its vantage points, writing any refusal.
func (rt *Router) monitorInput(w http.ResponseWriter, r *http.Request) (monitor.CreateInput, bool) {
	var req monitorRequest
	if !decodeReqLimit(w, r, &req, 1<<16) {
		return monitor.CreateInput{}, false
	}
	enabled := req.Enabled == nil || *req.Enabled
	m := monitor.Monitor{Name: req.Name, Kind: req.Kind, Enabled: enabled,
		Interval: time.Duration(req.IntervalSeconds) * time.Second, Timeout: time.Duration(req.TimeoutMS) * time.Millisecond,
		Spec: monitor.Spec{URL: req.URL, Method: req.Method, Expect: req.Expect, Contains: req.Contains,
			FollowRedirects: req.FollowRedirects, Host: req.Host, Port: req.Port,
			StatusLink: req.StatusLink, LinkConfirmFailures: req.LinkConfirmFailures, LinkRecoverySeconds: req.LinkRecoverySeconds,
			GraceSeconds: req.GraceSeconds, SDKCheckIns: req.SDKCheckIns, WarnDays: req.WarnDays, CritDays: req.CritDays, NodeID: req.NodeID, Locations: req.Locations,
			JSON: req.JSON, ResponseHeaders: req.ResponseHeaders}}
	if !rt.authorizeVantagePoints(w, r, req.NodeID, req.Locations) {
		return monitor.CreateInput{}, false
	}
	steps, values := toMonitorSteps(req.Steps)
	m.Spec.Steps = steps
	return monitor.CreateInput{Monitor: m, Headers: req.Headers, Steps: values}, true
}

func (rt *Router) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	svc := rt.monitorsReady(w)
	if svc == nil {
		return
	}
	in, ok := rt.monitorInput(w, r)
	if !ok {
		return
	}
	created, err := svc.Create(r.Context(), in)
	if err != nil {
		rt.monitorError(w, "create monitor", err)
		return
	}
	writeJSON(w, http.StatusCreated, toMonitorResource(created))
}

// monitorTestsPerMinute caps one caller's test runs, each an outbound probe.
const monitorTestsPerMinute = 20

// monitorTestsInFlight caps one caller's test runs open at once: a slow target holds its probe until the timeout.
const monitorTestsInFlight = 3

// beginMonitorTest takes one of caller's in-flight slots; done gives it back.
func (rt *Router) beginMonitorTest(caller string) (done func(), ok bool) {
	rt.monitorTestMu.Lock()
	defer rt.monitorTestMu.Unlock()
	if rt.monitorTestsOpen[caller] >= monitorTestsInFlight {
		return nil, false
	}
	if rt.monitorTestsOpen == nil {
		rt.monitorTestsOpen = map[string]int{}
	}
	rt.monitorTestsOpen[caller]++
	return func() {
		rt.monitorTestMu.Lock()
		defer rt.monitorTestMu.Unlock()
		if rt.monitorTestsOpen[caller]--; rt.monitorTestsOpen[caller] <= 0 {
			delete(rt.monitorTestsOpen, caller)
		}
	}, true
}

// monitorTestResponse carries classes and timings only, never a reply body or header value.
type monitorTestResponse struct {
	OK        bool                  `json:"ok"`
	LatencyMS int                   `json:"latency_ms"`
	Code      int                   `json:"code,omitempty"`
	Reason    string                `json:"reason,omitempty"`
	Degraded  bool                  `json:"degraded,omitempty"`
	Locations []monitorTestLocation `json:"locations,omitempty"`
}

type monitorTestLocation struct {
	Location  string `json:"location"`
	Status    string `json:"status"`
	LatencyMS int    `json:"latency_ms"`
	Code      int    `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func (rt *Router) handleTestMonitor(w http.ResponseWriter, r *http.Request) {
	svc := rt.monitorsReady(w)
	if svc == nil {
		return
	}
	rt.monitorTestOnce.Do(func() { rt.monitorTestLimit = newAPIRateLimiter(monitorTestsPerMinute) })
	caller, ok := rt.probeCaller(w, r)
	if !ok {
		return
	}
	if allowed, retry := rt.monitorTestLimit.allow(caller); !allowed {
		writeRateLimited(w, retry)
		return
	}
	done, ok := rt.beginMonitorTest(caller)
	if !ok {
		writeRateLimited(w, time.Second)
		return
	}
	defer done()
	in, ok := rt.monitorInput(w, r)
	if !ok {
		return
	}
	res, err := svc.Test(r.Context(), in)
	if err != nil {
		rt.monitorError(w, "test monitor", err)
		return
	}
	out := monitorTestResponse{OK: res.OK, LatencyMS: res.LatencyMS, Code: res.Code, Reason: res.Reason, Degraded: res.Degraded}
	for _, l := range res.Locations {
		out.Locations = append(out.Locations, monitorTestLocation{Location: l.Location, Status: l.Status, LatencyMS: l.LatencyMS, Code: l.Code, Reason: l.Reason})
	}
	writeJSON(w, http.StatusOK, out)
}

// authorizeVantagePoints requires the node operations ability on every node asked to run probes.
func (rt *Router) authorizeVantagePoints(w http.ResponseWriter, r *http.Request, nodeID string, locations []string) bool {
	var ids []string
	for _, id := range append([]string{nodeID}, locations...) {
		if id != "" && id != monitor.Location {
			ids = append(ids, id)
		}
	}
	refs := make([]resourceRef, 0, len(ids))
	for _, id := range ids {
		refs = append(refs, nodeRef(id))
	}
	if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusBadRequest, "node not found"), refs...) {
		return false
	}
	for _, id := range ids {
		if rt.nodes == nil {
			break
		}
		if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
			writeError(w, http.StatusBadRequest, "node not found")
			return false
		} else if err != nil {
			rt.internalError(w, "api: monitor location lookup failed", err)
			return false
		}
	}
	return true
}

func (rt *Router) handleUpdateMonitorLink(w http.ResponseWriter, r *http.Request) {
	svc := rt.monitorsReady(w)
	if svc == nil {
		return
	}
	var req monitorLinkRequest
	if !decodeReqLimit(w, r, &req, 1<<16) {
		return
	}
	edits := req.monitorDefinitionPatch != (monitorDefinitionPatch{})
	if req.StatusLink == nil && req.Enabled == nil && !edits {
		writeError(w, http.StatusBadRequest, "nothing to update")
		return
	}
	id := r.PathValue("id")
	if edits {
		rt.updateMonitorDefinition(w, r, svc, id, req)
		return
	}
	var m monitor.Monitor
	var err error
	if req.StatusLink != nil {
		m, err = svc.SetStatusLink(r.Context(), id, monitor.StatusLink{Enabled: *req.StatusLink,
			ConfirmFailures: req.LinkConfirmFailures, RecoverySeconds: req.LinkRecoverySeconds})
	}
	if err == nil && req.Enabled != nil {
		m, err = svc.SetEnabled(r.Context(), id, *req.Enabled)
	}
	if err != nil {
		rt.monitorError(w, "update monitor", err)
		return
	}
	writeJSON(w, http.StatusOK, toMonitorResource(m))
}

// errMonitorEditRefused stops an update whose refusal is already written.
var errMonitorEditRefused = errors.New("api: monitor edit refused")

func (rt *Router) updateMonitorDefinition(w http.ResponseWriter, r *http.Request, svc MonitorService, id string, req monitorLinkRequest) {
	updated, err := svc.Update(r.Context(), id, func(cur monitor.Monitor) (monitor.CreateInput, error) {
		next := req.apply(cur)
		if req.StatusLink != nil {
			next.Spec.StatusLink, next.Spec.LinkConfirmFailures, next.Spec.LinkRecoverySeconds = *req.StatusLink, req.LinkConfirmFailures, req.LinkRecoverySeconds
		}
		patchField(&next.Enabled, req.Enabled)
		probe := req.monitorDefinitionPatch
		probe.Name = nil
		// The kept nodes are checked too: a new target would otherwise probe from a node the caller cannot use.
		if probe != (monitorDefinitionPatch{}) && !rt.authorizeVantagePoints(w, r, next.Spec.NodeID, next.Spec.Locations) {
			return monitor.CreateInput{}, errMonitorEditRefused
		}
		in := monitor.CreateInput{Monitor: next}
		if req.Steps != nil {
			in.Monitor.Spec.Steps, in.Steps = toMonitorSteps(*req.Steps)
		}
		if req.Headers != nil {
			in.Headers = *req.Headers
		}
		return in, nil
	})
	if errors.Is(err, errMonitorEditRefused) {
		return
	}
	if err != nil {
		rt.monitorError(w, "update monitor", err)
		return
	}
	writeJSON(w, http.StatusOK, toMonitorResource(updated))
}

func (rt *Router) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	svc := rt.monitorsReady(w)
	if svc == nil {
		return
	}
	if err := svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		rt.monitorError(w, "delete monitor", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleMonitorResults(w http.ResponseWriter, r *http.Request) {
	svc := rt.monitorsReady(w)
	if svc == nil {
		return
	}
	var window time.Duration
	if v := r.URL.Query().Get("window"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			writeError(w, http.StatusBadRequest, "window must be a positive duration such as 24h")
			return
		}
		window = d
	}
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = n
	}
	id := r.PathValue("id")
	h, err := svc.Results(r.Context(), id, window, limit)
	if err != nil {
		rt.monitorError(w, "monitor results", err)
		return
	}
	out := monitorResultsResponse{MonitorID: id, Raw: make([]monitorResultResource, 0, len(h.Raw)), Rollup: make([]monitorRollupResource, 0, len(h.Rollup))}
	for _, x := range h.Raw {
		out.Raw = append(out.Raw, monitorResultResource{At: x.At, OK: x.OK, LatencyMS: x.LatencyMS, Code: x.Code, Reason: x.Reason})
	}
	for _, x := range h.Rollup {
		avg := 0
		if okN := x.Total - x.Failed; okN > 0 {
			avg = int(x.LatSum / int64(okN))
		}
		out.Rollup = append(out.Rollup, monitorRollupResource{Bucket: x.Bucket, Total: x.Total, Failed: x.Failed, AvgLatencyMS: avg, MaxLatencyMS: x.LatMax})
	}
	for _, x := range h.Locations {
		out.Locations = append(out.Locations, monitorLocationResource{At: x.At, Location: x.Location, Status: x.Status, LatencyMS: x.LatencyMS, Code: x.Code, Reason: x.Reason})
	}
	writeJSON(w, http.StatusOK, out)
}
