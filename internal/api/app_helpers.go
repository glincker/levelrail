package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	helperKindInit    = "init"
	helperKindSidecar = "sidecar"

	helperRunning   = "running"
	helperExited    = "exited"
	helperSucceeded = "succeeded"
	helperFailed    = "failed"
	helperNotRun    = "not_run"
	helperMissing   = "missing"
	helperUnknown   = "unknown"

	// Condition reasons the application controller sets for a failed helper.
	conditionReasonInitFailed    = "InitContainerFailed"
	conditionReasonSidecarFailed = "SidecarFailed"
	helperOutputMarker           = ", last output: "
)

var errHelperRuntime = errors.New("node runtime routing is not configured")

// appHelperResource is one init step or sidecar instance. It never carries
// the command, env or any free-text error of the helper.
type appHelperResource struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Image        string `json:"image,omitempty"`
	Replica      int    `json:"replica"`
	State        string `json:"state"`
	ExitCode     *int   `json:"exit_code,omitempty"`
	OOMKilled    bool   `json:"oom_killed,omitempty"`
	RestartCount int    `json:"restart_count,omitempty"`
}

// helperFailure is the failed helper named by the app's Ready condition.
type helperFailure struct {
	kind, name, detail string
}

func helperFailureFrom(conditions []reconcile.Condition) *helperFailure {
	// ref: 6f2bf3ef476a
	for _, c := range conditions {
		if c.Type != reconcile.ConditionTypeReady || c.Status == reconcile.ConditionTrue {
			continue
		}
		f := &helperFailure{}
		prefix := ""
		switch c.Reason {
		case conditionReasonInitFailed:
			f.kind, prefix = helperKindInit, `init container "`
		case conditionReasonSidecarFailed:
			f.kind, prefix = helperKindSidecar, `sidecar "`
		default:
			continue
		}
		_, rest, ok := strings.Cut(c.Message, prefix)
		if !ok {
			continue
		}
		name, detail, ok := strings.Cut(rest, `": `)
		if !ok {
			continue
		}
		f.name, f.detail = name, detail
		return f
	}
	return nil
}

func (f *helperFailure) matches(kind, name string) bool {
	return f != nil && f.kind == kind && f.name == name
}

func (f *helperFailure) exitCode() *int {
	_, rest, ok := strings.Cut(f.detail, "exited ")
	if !ok || !strings.HasPrefix(f.detail, "exited ") {
		return nil
	}
	num, _, _ := strings.Cut(rest, ",")
	n, err := strconv.Atoi(num)
	if err != nil {
		return nil
	}
	return &n
}

// helperNodeID is the node replica i of svc runs on.
func helperNodeID(svc *store.DesiredService, i int) string {
	if i < len(svc.ReplicaNodes) {
		return svc.ReplicaNodes[i]
	}
	return svc.NodeID
}

// inspectHelper finds a helper container by its derived name, ignoring one
// another control-plane instance created on a shared daemon.
func (rt *Router) inspectHelper(ctx context.Context, nodeID, name string) (docker.Runtime, *docker.ContainerState, error) {
	if rt.execRuntime == nil {
		return nil, nil, errHelperRuntime
	}
	node, err := rt.execRuntime(nodeID)
	if err != nil {
		return nil, nil, err
	}
	state, err := node.InspectByName(ctx, name)
	if err != nil || state == nil {
		return node, nil, err
	}
	if src, ok := rt.appGroups.(interface {
		GetOrCreateInstanceID(ctx context.Context) (string, error)
	}); ok {
		id, err := src.GetOrCreateInstanceID(ctx)
		if label := state.Labels[spec.InstanceLabelKey]; err == nil && label != "" && label != id {
			return node, nil, nil
		}
	}
	return node, state, nil
}

func (rt *Router) helperConditions(ctx context.Context, svc *store.DesiredService) []reconcile.Condition {
	if rt.deploys == nil {
		return nil
	}
	conditions, err := rt.appStatusConditions(ctx, *svc)
	if err != nil {
		rt.logger.Warn("api: helper status: load conditions failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return nil
	}
	return conditions
}

// appHelpers reads the state of every init step and sidecar from the app's
// node. note is set when the node could not be asked.
func (rt *Router) appHelpers(ctx context.Context, svc *store.DesiredService) (out []appHelperResource, note string) {
	if len(svc.InitContainers) == 0 && len(svc.Sidecars) == 0 {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	conditions := rt.helperConditions(ctx, svc)
	failure := helperFailureFrom(conditions)
	ready := false
	for _, c := range conditions {
		ready = ready || (c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue)
	}
	unreachable := func(err error) {
		if note == "" {
			rt.logger.Warn("api: helper status: inspect failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			note = "container state is not available from this app's node"
		}
	}

	failedStep := -1
	for i, ic := range svc.InitContainers {
		if failure.matches(helperKindInit, ic.Name) {
			failedStep = i
		}
	}
	for i, ic := range svc.InitContainers {
		h := appHelperResource{Kind: helperKindInit, Name: ic.Name, Image: ic.Image, State: helperUnknown}
		_, state, err := rt.inspectHelper(ctx, helperNodeID(svc, 0), application.InitContainerName(svc.Name, ic.Name))
		switch {
		case err != nil:
			unreachable(err)
		case state != nil && state.Running:
			h.State = helperRunning
		case i == failedStep:
			h.State, h.ExitCode = helperFailed, failure.exitCode()
		case failedStep >= 0 && i > failedStep:
			h.State = helperNotRun
		case failedStep >= 0 || ready:
			h.State = helperSucceeded
		}
		out = append(out, h)
	}

	image := application.NameImage(*svc)
	for i := range max(svc.Replicas, store.DefaultReplicas) {
		target := application.ReplicaContainerName(svc.Name, image, svc.RestartNonce, i)
		for _, sc := range svc.Sidecars {
			h := appHelperResource{Kind: helperKindSidecar, Name: sc.Name, Image: sc.Image, Replica: i, State: helperUnknown}
			name := application.SidecarContainerName(target, sc.Name)
			node, state, err := rt.inspectHelper(ctx, helperNodeID(svc, i), name)
			switch {
			case err != nil:
				unreachable(err)
			case state == nil:
				h.State = helperMissing
			case state.Running:
				h.State = helperRunning
			default:
				h.State = helperExited
			}
			if state != nil {
				if ei, ok := node.(docker.ExitStateInspector); ok {
					if es, err := ei.InspectExitState(ctx, name); err == nil && es != nil {
						h.RestartCount, h.OOMKilled = es.RestartCount, es.OOMKilled
						if !es.Running {
							code := es.ExitCode
							h.ExitCode = &code
						}
					}
				}
			}
			if h.State != helperRunning && failure.matches(helperKindSidecar, sc.Name) {
				h.State = helperFailed
			}
			out = append(out, h)
		}
	}
	return out, note
}

// helperDeclared reports whether the app itself declares this helper. It is
// the only gate between a request and a container name.
func helperDeclared(svc *store.DesiredService, kind, name string) bool {
	if kind == helperKindInit {
		for _, ic := range svc.InitContainers {
			if ic.Name == name {
				return true
			}
		}
		return false
	}
	for _, sc := range svc.Sidecars {
		if sc.Name == name {
			return true
		}
	}
	return false
}

// handleHelperLogs answers GET /apps/{name}/logs?init= or ?sidecar=. Helper
// output is not collected, so it is read from the node; a removed container
// falls back to the output kept with the failure.
func (rt *Router) handleHelperLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, name := helperKindSidecar, q.Get(helperKindSidecar)
	if q.Has(helperKindInit) {
		if q.Has(helperKindSidecar) {
			writeError(w, http.StatusBadRequest, "give init or sidecar, not both")
			return
		}
		kind, name = helperKindInit, q.Get(helperKindInit)
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	if !helperDeclared(svc, kind, name) {
		writeError(w, http.StatusNotFound, "this app has no "+kind+" with that name")
		return
	}
	replica := 0
	if v := q.Get("replica"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n >= max(svc.Replicas, store.DefaultReplicas) {
			writeError(w, http.StatusBadRequest, "replica is out of range")
			return
		}
		replica = n
	}
	limit, err := parseLimitParam(q.Get("limit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if most := rt.logDownloadMaxLines(r.Context()); limit <= 0 || limit > most {
		limit = most
	}
	minLevel, err := parseLevelParam(q.Get("level"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	containerName := application.InitContainerName(svc.Name, name)
	if kind == helperKindSidecar {
		containerName = application.SidecarContainerName(application.ReplicaContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce, replica), name)
	}
	ctx, cancel := context.WithTimeout(r.Context(), envDurationOr(envDiagnoseProbeBudget, defaultProbeBudget))
	defer cancel()
	node, state, err := rt.inspectHelper(ctx, helperNodeID(svc, replica), containerName)
	if err != nil {
		rt.logger.Warn("api: helper logs: inspect failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "app's node is not currently reachable")
		return
	}

	// Rules load before any output is read: without them nothing is returned.
	var rules []telemetry.PipelineRule
	if rt.logPipelines != nil {
		if rules, err = rt.logPipelines.GetLogPipeline(r.Context(), resourceIDForApp(svc.Name)); err != nil {
			rt.logger.Warn("api: helper logs: load log rules failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			writeError(w, http.StatusInternalServerError, "could not load this app's log rules")
			return
		}
	}

	var entries []telemetry.LogEntry
	complete := true
	if state != nil {
		reader, ok := node.(containerLogReader)
		if !ok {
			writeError(w, http.StatusNotImplemented, "helper logs are not supported on this app's node")
			return
		}
		entries, complete, err = tailHelperLogs(ctx, reader, state.ID, rt.logDownloadMaxLines(r.Context()))
		if err != nil && len(entries) == 0 {
			rt.logger.Warn("api: helper logs: read failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			writeError(w, http.StatusBadGateway, "could not read logs from this app's node")
			return
		}
	}
	if len(entries) == 0 {
		entries = failureLogEntries(rt.helperConditions(r.Context(), svc), kind, name)
	}
	if entries, err = redactHelperEntries(rules, entries); err != nil {
		rt.logger.Warn("api: helper logs: apply log rules failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "could not apply this app's log rules")
		return
	}

	entries = filterLogs(filterLogsByLevel(entries, minLevel), q.Get("stream"), nil)
	if text := strings.ToLower(q.Get("q")); text != "" {
		kept := entries[:0:0]
		for _, e := range entries {
			if strings.Contains(strings.ToLower(e.Message), text) {
				kept = append(kept, e)
			}
		}
		entries = kept
	}
	total := len(entries)
	if total > limit {
		entries = entries[total-limit:]
	}
	if !complete && len(entries) > 0 {
		entries = append(entries, telemetry.LogEntry{Stream: "stderr", Timestamp: time.Now(), Message: helperIncompleteNote})
	}
	out := make([]logEntryResource, len(entries))
	for i, e := range entries {
		out[i] = toLogEntryResource(e)
	}
	writeJSON(w, http.StatusOK, logsResponse{Entries: out, Total: total, Containers: countLogContainers(entries)})
}

const helperIncompleteNote = "Newest lines are missing: reading this container from its node ran out of time."

// redactHelperEntries gives live and retained helper output the same rules as
// collected logs: the app's pipeline first, then secret masking.
func redactHelperEntries(rules []telemetry.PipelineRule, entries []telemetry.LogEntry) ([]telemetry.LogEntry, error) {
	out, err := telemetry.FilterEntries(rules, entries)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Message = secretmask.Mask(out[i].Message)
	}
	return out, nil
}

// tailHelperLogs returns the newest keep lines. A remote node answers one
// bounded batch from the cursor, so it reads on until caught up; complete is
// false when time ran out first.
func tailHelperLogs(ctx context.Context, reader containerLogReader, id string, keep int) (entries []telemetry.LogEntry, complete bool, err error) {
	newestOnly := func() {
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Timestamp.Before(entries[j].Timestamp) })
		if len(entries) > keep {
			entries = entries[len(entries)-keep:]
		}
	}
	defer newestOnly()
	started := time.Now()
	var since time.Time
	for ctx.Err() == nil {
		lines, errs := reader.Logs(ctx, id, false, since)
		next := since
		for l := range lines {
			if l.Timestamp.Before(since) {
				continue
			}
			entries = append(entries, telemetry.LogEntry{ContainerID: id, Stream: l.Stream, Timestamp: l.Timestamp, Message: l.Message})
			if len(entries) >= 2*keep {
				newestOnly()
			}
			if after := l.Timestamp.Add(time.Nanosecond); after.After(next) {
				next = after
			}
		}
		if err := <-errs; err != nil && ctx.Err() == nil {
			return entries, false, err
		}
		if ctx.Err() != nil {
			break
		}
		if !next.After(since) || next.After(started) {
			return entries, true, nil
		}
		since = next
	}
	return entries, false, nil
}

// failureLogEntries turns the output kept with a failed helper into log lines.
func failureLogEntries(conditions []reconcile.Condition, kind, name string) []telemetry.LogEntry {
	f := helperFailureFrom(conditions)
	if !f.matches(kind, name) {
		return nil
	}
	at := time.Time{}
	for _, c := range conditions {
		if c.Type == reconcile.ConditionTypeReady {
			at = c.LastTransitionTime
		}
	}
	summary, output, _ := strings.Cut(f.detail, helperOutputMarker)
	var out []telemetry.LogEntry
	for _, line := range append(strings.Split(output, "\n"), kind+" "+name+" failed: "+summary) {
		if line != "" {
			out = append(out, telemetry.LogEntry{Stream: "stderr", Timestamp: at, Message: line})
		}
	}
	return out
}
