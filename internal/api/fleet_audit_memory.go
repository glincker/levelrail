package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/rightsizing"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Why the memory plan shows no value for an app, or will not write one.
const (
	memoryHoldBuildOnly = "build_only"
	memoryHoldCluster   = "cluster"
	memoryHoldCompose   = "compose"
	memoryHoldLocked    = "locked"
	memoryHoldNoWrite   = "no_write"
	memoryHoldProtected = "protected"
	memoryHoldSpread    = "spread"
	memoryHoldStatic    = "static_site"
	memoryHoldUnchecked = "unchecked"
	memoryHoldWorkers   = "workers"

	memoryNoHistory    = "not_enough_data"
	memoryNoTelemetry  = "telemetry_off"
	memoryHistoryError = "history_error"
	memoryLiveUnknown  = "live_unknown"
	memoryLiveAbove    = "live_above_history"
)

// dockerMinMemoryBytes is the smallest limit Docker accepts; below it no container can be created.
const dockerMinMemoryBytes = 6 << 20

// Outcome of one app in a memory limit write.
const (
	memoryLimitApplied  = "applied"
	memoryLimitSkipped  = "skipped"
	memoryLimitRefused  = "refused"
	memoryLimitDenied   = "denied"
	memoryLimitNotFound = "not_found"
	memoryLimitFailed   = "failed"
)

type memoryPlanApp struct {
	Name     string `json:"name"`
	ServerID string `json:"server_id"`
	Replicas int    `json:"replicas"`
	// Editable is false when this list may not write the app; Code and Reason say why.
	Editable bool   `json:"editable"`
	Code     string `json:"code,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Stack is the compose app whose file owns the limit.
	Stack          string `json:"stack,omitempty"`
	Samples        int    `json:"samples"`
	HistorySeconds int64  `json:"history_seconds"`
	Confidence     string `json:"confidence,omitempty"`
	P95Bytes       int64  `json:"p95_bytes"`
	P99Bytes       int64  `json:"p99_bytes"`
	PeakBytes      int64  `json:"peak_bytes"`
	CurrentBytes   int64  `json:"current_bytes"`
	// SuggestedBytes is absent when there is too little history: a limit is never guessed.
	SuggestedBytes int64 `json:"suggested_bytes,omitempty"`
	// MinimumBytes is the lowest value a write accepts with the usage known now.
	MinimumBytes int64 `json:"minimum_bytes"`
}

type memoryPlanServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// MemoryBytes is 0 when the server's size is not known.
	MemoryBytes int64 `json:"memory_bytes"`
	// LimitBytes sums the limits already set on this server, each times its replicas.
	LimitBytes int64 `json:"limit_bytes"`
	// SuggestedBytes sums the suggestions in this plan, each times its replicas.
	SuggestedBytes int64 `json:"suggested_bytes"`
	OverCommitted  bool  `json:"over_committed"`
}

type memoryPlanResource struct {
	WindowSeconds int64           `json:"window_seconds"`
	TelemetryOff  bool            `json:"telemetry_off"`
	Apps          []memoryPlanApp `json:"apps"`
	// Servers is only sent to a caller who can see every app on them.
	Servers []memoryPlanServer `json:"servers,omitempty"`
}

type memoryLimitItem struct {
	Name        string `json:"name"`
	MemoryBytes int64  `json:"memory_bytes"`
}

type memoryLimitsRequest struct {
	Limits []memoryLimitItem `json:"limits"`
}

type memoryLimitResult struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Message     string `json:"message,omitempty"`
	MemoryBytes int64  `json:"memory_bytes"`
	// AppliedLive is true when every replica already has the limit.
	AppliedLive     bool `json:"applied_live"`
	AppliedReplicas int  `json:"applied_replicas"`
	Replicas        int  `json:"replicas"`
}

type memoryLimitsResponse struct {
	Results []memoryLimitResult `json:"results"`
	Counts  map[string]int      `json:"counts"`
}

func lacksMemoryLimit(svc store.DesiredService) bool {
	// ref: b7475659a21b
	// Same rule as buildFleetAudit, so the plan lists exactly the apps the audit names.
	return svc.Resources == nil || svc.Resources.MemoryBytes == 0
}

// memoryLimitHold says why svc's limit may not be written from the fleet list, or "".
func (rt *Router) memoryLimitHold(ctx context.Context, svc store.DesiredService) (code, reason string) {
	if svc.BuildOnly() {
		return memoryHoldBuildOnly, buildOnlyDeployMessage
	}
	if _, ok := rt.appK8sTargetOf(ctx, svc.Name); ok {
		return memoryHoldCluster, "runs on a Kubernetes cluster, set the limit in the app's own settings"
	}
	if rt.isStaticSiteApp(ctx, svc.Name) {
		return memoryHoldStatic, "a static site has no container to limit"
	}
	stack, err := rt.composeOwnerOf(ctx, svc)
	if err != nil {
		rt.logger.Error("api: fleet memory: check compose owner failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return memoryHoldUnchecked, "could not check whether a compose file owns this limit, try again"
	}
	if stack != "" {
		return memoryHoldCompose, "the compose file of " + stack + " owns this limit, set it there and deploy"
	}
	if len(svc.ReplicaNodes) > 0 {
		return memoryHoldSpread, "its replicas run on several servers and their use is not measured per server, set the limit in the app's own settings"
	}
	worker, err := rt.workerWithoutMemory(ctx, svc.Name)
	if err != nil {
		rt.logger.Error("api: fleet memory: read processes failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return memoryHoldUnchecked, "could not check whether a worker would share this limit, try again"
	}
	if worker != "" {
		return memoryHoldWorkers, "worker " + worker + " has no memory limit of its own and would get this one, but its use is not measured; give it its own limit first"
	}
	if msg := rt.appProtectedReason(ctx, svc.Name); msg != "" {
		return memoryHoldLocked, msg
	}
	env, held, err := rt.protectedEnvironmentOf(ctx, svc.Name)
	if err != nil {
		rt.logger.Error("api: fleet memory: check protected environment failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return memoryHoldUnchecked, "could not check whether this app needs deploy approval, try again"
	}
	if held {
		return memoryHoldProtected, approvalStateText(env) + hintRuntimeChangeProtected
	}
	return "", ""
}

// workerWithoutMemory names a worker process that would inherit the app's limit, or "".
func (rt *Router) workerWithoutMemory(ctx context.Context, name string) (string, error) {
	ps, ok := rt.apps.(processAPIStore)
	if !ok {
		return "", nil
	}
	procs, err := ps.GetServiceProcesses(ctx, name)
	if err != nil {
		return "", err
	}
	for _, worker := range spec.WorkerNames(procs) {
		res, err := store.ProcessResources(nil, procs[worker])
		if err != nil {
			return "", fmt.Errorf("process %s: %w", worker, err)
		}
		if res == nil || res.MemoryBytes == 0 {
			return worker, nil
		}
	}
	return "", nil
}

// composeOwnerOf is the compose app svc belongs to, or "" when it stands alone.
func (rt *Router) composeOwnerOf(ctx context.Context, svc store.DesiredService) (string, error) {
	if svc.AppID == "" || svc.AppID == svc.Name {
		return "", nil
	}
	_, err := rt.composeMembers(ctx, svc.AppID)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return svc.AppID, nil
}

// appMemoryUse is what the usage history says about one app.
type appMemoryUse struct {
	rec      rightsizing.DimensionRecommendation
	coverage time.Duration
	peak     int64
	latest   int64
	// suggested is 0 unless the history is long enough to back a value.
	suggested int64
}

// readAppMemoryUse reads the sizing window with the same settings as the single-app suggestion.
func (rt *Router) readAppMemoryUse(ctx context.Context, name string, lookback time.Duration, tuning rightsizing.Tuning, now time.Time) (appMemoryUse, error) {
	var use appMemoryUse
	if rt.telemetry == nil {
		return use, nil
	}
	worst, err := telemetry.QueryWorstReplica(ctx, rt.telemetry, resourceIDForApp(name), "memory_usage_bytes", rt.replicaSeriesCap(ctx), now.Add(-lookback), now)
	if err != nil {
		return use, fmt.Errorf("read memory history: %w", err)
	}
	use.rec = rightsizing.Recommend(rightsizing.Input{
		ServiceName: name, Now: now, LookbackWindow: lookback, Tuning: tuning,
		MemorySamples: toRightsizingSamples(worst.Samples),
	}).Memory
	if len(worst.Samples) == 0 {
		return use, nil
	}
	first, last := worst.Samples[0], worst.Samples[0]
	for _, s := range worst.Samples {
		use.peak = max(use.peak, ceilBytes(s.Value))
		if s.Timestamp.Before(first.Timestamp) {
			first = s
		}
		if s.Timestamp.After(last.Timestamp) {
			last = s
		}
	}
	use.coverage, use.latest = now.Sub(first.Timestamp), ceilBytes(last.Value)
	if use.rec.DataSufficient {
		use.suggested = use.rec.SuggestedLimit
		// p95 hides short spikes, and a limit under a peak already seen would kill the app at the next one.
		if use.suggested <= use.peak {
			use.suggested = rightsizing.RoundMemoryUp(float64(use.peak) * tuning.MemoryHeadroom())
		}
	}
	return use, nil
}

func ceilBytes(v float64) int64 { return int64(math.Ceil(v)) }

// liveMemory is what the app's containers use now.
type liveMemory struct {
	used int64
	// running is false for a stopped app, which has nothing to read.
	running bool
	// known is false when any replica of an app that should run could not be read.
	known bool
	// timedOut marks a server that did not answer, so a list does not wait for it again.
	timedOut bool
}

// liveAppMemory reads the busiest replica now, each on the node it runs on.
func (rt *Router) liveAppMemory(ctx context.Context, svc store.DesiredService) liveMemory {
	if rt.execRuntime == nil {
		return liveMemory{}
	}
	ctx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	var out liveMemory
	for i, name := range desiredServiceContainerNames(svc) {
		runtime, err := rt.execRuntime(helperNodeID(&svc, i))
		if err != nil {
			return liveMemory{timedOut: ctx.Err() != nil}
		}
		state, err := runtime.InspectByName(ctx, name)
		if err != nil {
			return liveMemory{timedOut: ctx.Err() != nil}
		}
		if state == nil || !state.Running {
			if svc.Suspended {
				continue
			}
			// A replica that is missing now comes back later, and its use is not known.
			return liveMemory{timedOut: ctx.Err() != nil}
		}
		inspector, ok := runtime.(docker.StatsInspector)
		if !ok {
			return liveMemory{timedOut: ctx.Err() != nil}
		}
		stats, err := inspector.Stats(ctx, state.ID)
		if err != nil {
			return liveMemory{timedOut: ctx.Err() != nil}
		}
		out.running = true
		out.used = max(out.used, int64(min(stats.MemoryUsageBytes, math.MaxInt64))) //nolint:gosec // capped to the int64 range
	}
	out.known = true
	return out
}

// memoryFloor is the lowest limit that keeps the headroom above current use, sits above the
// p99 and is accepted by Docker.
func memoryFloor(use appMemoryUse, live liveMemory, tuning rightsizing.Tuning) int64 {
	return max(dockerMinMemoryBytes, ceilBytes(float64(live.used)*tuning.MemoryHeadroom()), ceilBytes(use.rec.P99Usage)+1)
}

// handleGetFleetMemoryPlan suggests a memory limit for every app without one, from its own usage.
// It changes nothing. An app with too little history gets a reason instead of a value.
func (rt *Router) handleGetFleetMemoryPlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		rt.internalError(w, "api: fleet memory plan", err)
		return
	}
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: fleet memory plan: resolve caller", err)
		return
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: fleet memory plan: resolve caller", err)
		return
	}
	lookback, tuning := rt.sizingSettings(ctx)
	now := time.Now()
	out := memoryPlanResource{WindowSeconds: int64(lookback / time.Second), TelemetryOff: rt.telemetry == nil, Apps: []memoryPlanApp{}}
	silent := map[string]bool{}
	for _, svc := range svcs {
		if !lacksMemoryLimit(svc) || !canRead(svc.Name) {
			continue
		}
		mayWrite, err := actor.allowed(ctx, AbilityWrite, appRef(svc.Name))
		if err != nil {
			rt.internalError(w, "api: fleet memory plan: check access", err, slog.String("name", svc.Name))
			return
		}
		out.Apps = append(out.Apps, rt.planAppMemory(ctx, svc, mayWrite, lookback, tuning, now, silent))
	}
	slices.SortFunc(out.Apps, func(a, b memoryPlanApp) int { return cmp.Compare(a.Name, b.Name) })
	// Server totals reveal what other apps use, so a scoped caller never gets them.
	if !filtered {
		if out.Servers, err = rt.memoryPlanServers(ctx, svcs, out.Apps, now.Add(-lookback), now); err != nil {
			rt.internalError(w, "api: fleet memory plan: server totals", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// planAppMemory builds one row. silent collects the servers that did not answer in time.
func (rt *Router) planAppMemory(ctx context.Context, svc store.DesiredService, mayWrite bool, lookback time.Duration, tuning rightsizing.Tuning, now time.Time, silent map[string]bool) memoryPlanApp {
	row := memoryPlanApp{Name: svc.Name, ServerID: rt.advisorNodeOf(svc.NodeID), Replicas: max(svc.Replicas, 1), Editable: true}
	if code, reason := rt.memoryLimitHold(ctx, svc); code != "" {
		row.Editable, row.Code, row.Reason = false, code, reason
		if code == memoryHoldCompose {
			row.Stack = svc.AppID
		}
	} else if !mayWrite {
		row.Editable, row.Code, row.Reason = false, memoryHoldNoWrite, "you may view this app but not change it"
	}
	explain := func(code, reason string) {
		if row.Code == "" {
			row.Code, row.Reason = code, reason
		}
	}
	block := func(code, reason string) {
		if row.Editable {
			row.Editable, row.Code, row.Reason = false, code, reason
		}
	}
	use, err := rt.readAppMemoryUse(ctx, svc.Name, lookback, tuning, now)
	if err != nil {
		rt.logger.Warn("api: fleet memory plan: usage", slog.String("name", svc.Name), slog.String("error", err.Error()))
		block(memoryHistoryError, "the usage history could not be read, try again")
		return row
	}
	row.Samples, row.HistorySeconds = use.rec.SampleCount, int64(use.coverage/time.Second)
	row.P95Bytes, row.P99Bytes = ceilBytes(use.rec.P95Usage), ceilBytes(use.rec.P99Usage)
	row.PeakBytes, row.CurrentBytes = use.peak, use.latest
	if row.Samples > 0 {
		row.Confidence = use.rec.Confidence
	}
	row.MinimumBytes = memoryFloor(use, liveMemory{}, tuning)
	if !row.Editable {
		return row
	}
	var live liveMemory
	if !silent[row.ServerID] {
		live = rt.liveAppMemory(ctx, svc)
		silent[row.ServerID] = live.timedOut
	}
	if !live.known {
		block(memoryLiveUnknown, "not every running copy could be read, so its memory use is not known, try again")
		return row
	}
	if live.running {
		row.CurrentBytes = live.used
	}
	row.MinimumBytes = memoryFloor(use, live, tuning)
	if !live.running && row.Samples == 0 {
		block(memoryNoHistory, "not enough data yet: the app is stopped and has no usage history")
		return row
	}
	if rt.telemetry == nil {
		explain(memoryNoTelemetry, "usage history is off on this server, so there is nothing to base a value on")
		return row
	}
	if use.suggested == 0 {
		if row.Samples == 0 {
			explain(memoryNoHistory, "not enough data yet: no usage history")
		} else {
			explain(memoryNoHistory, "not enough data yet: "+rightsizing.HumanDuration(use.coverage)+" of usage history")
		}
		return row
	}
	if use.suggested < row.MinimumBytes {
		explain(memoryLiveAbove, "the app uses more now than its history shows, so there is no safe value yet")
		return row
	}
	row.SuggestedBytes = use.suggested
	return row
}

// memoryPlanServers totals set and suggested limits per server against its memory.
func (rt *Router) memoryPlanServers(ctx context.Context, svcs []store.DesiredService, plan []memoryPlanApp, from, now time.Time) ([]memoryPlanServer, error) {
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	local := rt.advisorNodeOf("")
	names := map[string]string{local: local}
	for _, n := range nodes {
		names[n.ID] = n.Name
	}
	byID := map[string]*memoryPlanServer{}
	server := func(id string) *memoryPlanServer {
		if byID[id] == nil {
			byID[id] = &memoryPlanServer{ID: id, Name: cmp.Or(names[id], id)}
		}
		return byID[id]
	}
	for _, s := range svcs {
		if lacksMemoryLimit(s) {
			continue
		}
		// A cluster app does not use this server's memory.
		if _, ok := rt.appK8sTargetOf(ctx, s.Name); ok {
			continue
		}
		for i := range max(s.Replicas, 1) {
			server(rt.advisorNodeOf(helperNodeID(&s, i))).LimitBytes += s.Resources.MemoryBytes
		}
	}
	for _, d := range dbs {
		if d.Resources != nil && d.Resources.MemoryBytes > 0 {
			server(rt.advisorNodeOf(d.NodeID)).LimitBytes += d.Resources.MemoryBytes
		}
	}
	for _, a := range plan {
		server(a.ServerID).SuggestedBytes += a.SuggestedBytes * int64(a.Replicas)
	}
	out := make([]memoryPlanServer, 0, len(byID))
	for id, s := range byID {
		s.MemoryBytes = rt.serverMemoryBytes(ctx, id, id == local, from, now)
		s.OverCommitted = s.MemoryBytes > 0 && s.LimitBytes+s.SuggestedBytes > s.MemoryBytes
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b memoryPlanServer) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// serverMemoryBytes is a server's total memory, or 0 when it is not known.
func (rt *Router) serverMemoryBytes(ctx context.Context, nodeID string, local bool, from, now time.Time) int64 {
	if local {
		read := rt.hostMemory
		if read == nil {
			read = telemetry.HostMemoryBytes
		}
		if total, _, err := read(); err == nil {
			return total
		}
	}
	if rt.telemetry == nil {
		return 0
	}
	samples, err := rt.telemetry.QueryMetrics(ctx, nodeResourceID(nodeID), telemetry.MetricMemoryTotalBytes, from, now)
	if err != nil {
		rt.logger.Warn("api: fleet memory plan: server memory", slog.String("node", nodeID), slog.String("error", err.Error()))
	}
	if len(samples) == 0 {
		return 0
	}
	return int64(samples[len(samples)-1].Value)
}

// memoryLimitsProblem checks the request shape and returns the refusal text, empty when fine.
func (rt *Router) memoryLimitsProblem(ctx context.Context, req memoryLimitsRequest) string {
	if len(req.Limits) == 0 {
		return "name at least one app with its memory_bytes"
	}
	if limit := rt.bulkLimit(ctx, runtimesettings.KeyBulkMaxApps); len(req.Limits) > limit {
		return fmt.Sprintf("too many apps (%d, max %d)", len(req.Limits), limit)
	}
	seen := map[string]bool{}
	for _, it := range req.Limits {
		switch {
		case strings.TrimSpace(it.Name) == "":
			return "every entry needs an app name"
		case seen[it.Name]:
			return fmt.Sprintf("app %q is listed twice", it.Name)
		}
		seen[it.Name] = true
	}
	return ""
}

// handleSetFleetMemoryLimits sets a first memory limit on each named app and answers per app.
// Each app gets its own access, lock, quota and usage check, and one refusal never stops the rest.
// A running container takes the limit at once without a restart.
func (rt *Router) handleSetFleetMemoryLimits(w http.ResponseWriter, r *http.Request) {
	var req memoryLimitsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if msg := rt.memoryLimitsProblem(r.Context(), req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: fleet memory limits: resolve caller", err)
		return
	}
	principal, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: fleet memory limits: resolve caller", err)
		return
	}
	hidden := rt.retainedDeployServices(r.Context())
	out := memoryLimitsResponse{Results: make([]memoryLimitResult, 0, len(req.Limits)), Counts: map[string]int{}}
	for _, it := range req.Limits {
		res := memoryLimitResult{Name: it.Name, MemoryBytes: it.MemoryBytes}
		if hidden[it.Name] {
			res.Status, res.Message = memoryLimitNotFound, "app not found"
		} else {
			var live liveApplyCount
			res.Status, res.Message, live = rt.setFirstMemoryLimit(r, actor, it)
			res.AppliedReplicas, res.Replicas = live.Applied, live.Replicas
			res.AppliedLive = live.Applied > 0 && live.Applied == live.Replicas
		}
		if res.Status == memoryLimitApplied {
			// The limit is stored even if the caller hangs up, so its audit row must be too.
			rt.recordBulkAudit(context.WithoutCancel(r.Context()), r, principal, AbilityWrite, bulkActionSetMemory, it.Name)
		}
		out.Counts[res.Status]++
		out.Results = append(out.Results, res)
	}
	if out.Counts[memoryLimitApplied] > 0 {
		rt.advisor.invalidate()
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, out)
}

// setFirstMemoryLimit checks and writes one app's limit. It never replaces a limit that is already set.
func (rt *Router) setFirstMemoryLimit(r *http.Request, actor sleepActor, it memoryLimitItem) (status, msg string, live liveApplyCount) {
	ctx := r.Context()
	fail := func(what string, err error) (string, string, liveApplyCount) {
		rt.logger.Error("api: fleet memory limits: "+what, slog.String("name", it.Name), slog.String("error", err.Error()))
		return memoryLimitFailed, what + " failed, nothing changed for this app", live
	}
	gate := sleepBulkItem{Kind: bulkKindApp, Name: it.Name}
	allowed, err := rt.authorizeItemRoute(ctx, actor, AbilityWrite, "PUT /api/v1/apps/{name}", &gate)
	if err != nil {
		return fail("access check", err)
	}
	if !allowed {
		status = memoryLimitDenied
		if gate.Status == bulkNotFound {
			status = memoryLimitNotFound
		}
		return status, gate.Reasons[0].Detail, live
	}
	defer lockAppName(it.Name)()
	svc, err := rt.apps.GetDesiredService(ctx, it.Name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return memoryLimitNotFound, "app not found", live
	}
	if err != nil {
		return fail("loading the app", err)
	}
	if !lacksMemoryLimit(*svc) {
		return memoryLimitSkipped, "already has a limit of " + formatBulkMemory(svc.Resources.MemoryBytes), live
	}
	if code, reason := rt.memoryLimitHold(ctx, *svc); code != "" {
		return memoryLimitRefused, reason, live
	}
	if refusal := rt.memoryValueRefusal(ctx, *svc, it.MemoryBytes); refusal != "" {
		return memoryLimitRefused, refusal, live
	}
	limits := advisorLimitsOf(*svc)
	limits.MemoryBytes = it.MemoryBytes
	next := *svc
	next.Resources = resourcesWith(svc.Resources, limits)
	if err := validateServiceResources(next.Resources); err != nil {
		return memoryLimitRefused, err.Error(), live
	}
	release, denied := rt.bulkResizeQuota(ctx, *svc, next)
	if release == nil {
		return memoryLimitRefused, denied, live
	}
	defer release()
	saved, live, err := rt.saveAdvisorLimitsCounted(ctx, *svc, advisorDimensionMemory, 0, it.MemoryBytes)
	if errors.Is(err, errAdvisorStale) {
		return memoryLimitSkipped, "got a limit from someone else since the list was built", live
	}
	if errors.Is(err, store.ErrServiceNotFound) {
		return memoryLimitNotFound, "app not found", live
	}
	if err != nil {
		return fail("saving the limit", err)
	}
	for _, ev := range updateEvents(it.Name, *svc, saved) {
		rt.recordAppEvent(r, ev)
	}
	rt.changes.Publish(changeApps, it.Name)
	switch live.Applied {
	case 0:
		msg = "saved, takes effect when the container is next created"
	case live.Replicas:
		msg = "in effect now, not restarted"
	default:
		msg = fmt.Sprintf("applied to %d of %d, the rest when next created", live.Applied, live.Replicas)
	}
	return memoryLimitApplied, msg, live
}

// memoryValueRefusal compares a limit with usage read now, because the kernel kills an app above its limit.
func (rt *Router) memoryValueRefusal(ctx context.Context, svc store.DesiredService, limit int64) string {
	if limit < dockerMinMemoryBytes {
		return "a limit under " + formatMemoryUse(dockerMinMemoryBytes) + " is not accepted by Docker"
	}
	lookback, tuning := rt.sizingSettings(ctx)
	use, err := rt.readAppMemoryUse(ctx, svc.Name, lookback, tuning, time.Now())
	if err != nil {
		rt.logger.Warn("api: fleet memory limits: usage", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return "the usage history could not be read, so the limit cannot be checked"
	}
	live := rt.liveAppMemory(ctx, svc)
	if !live.known {
		return "current memory use could not be read on every replica, so the limit cannot be checked"
	}
	if !live.running && use.rec.SampleCount == 0 {
		return "the app is stopped and has no usage history, so the limit cannot be checked"
	}
	if limit >= memoryFloor(use, live, tuning) {
		return ""
	}
	if p99 := ceilBytes(use.rec.P99Usage); limit <= p99 {
		return fmt.Sprintf("%s is not above the usual peak (p99 %s), the app would be killed at the next one", formatMemoryUse(limit), formatMemoryUse(p99))
	}
	return fmt.Sprintf("%s is too close to current use (%s), use at least %s", formatMemoryUse(limit), formatMemoryUse(live.used), formatMemoryUse(memoryFloor(use, live, tuning)))
}

// formatMemoryUse rounds up to whole MiB, so a reading never looks smaller than it is.
func formatMemoryUse(n int64) string {
	return fmt.Sprintf("%d MiB", (n+advisorMiB-1)/advisorMiB)
}
