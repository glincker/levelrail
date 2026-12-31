package alerting

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// EventSource is the narrow Docker surface RestartTracker needs.
// *docker.Client satisfies this structurally (it already implements
// Runtime, which embeds Events).
type EventSource interface {
	Events(ctx context.Context) (<-chan docker.Event, <-chan error)
}

// ServiceLister is the narrow store surface RestartTracker needs to
// resolve a container name to the service that owns it.
// *store.DB satisfies this structurally.
type ServiceLister interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// RestartRecorder is the narrow store surface RestartTracker needs, defined here so internal/telemetry never imports alerting.
type RestartRecorder interface {
	RecordContainerRestart(ctx context.Context, serviceName string, at time.Time) error
}

const containerHashLen = 8

// RestartTracker counts each container start after a container's first as a restart, since a crashloop is repeated restarts.
type RestartTracker struct {
	mu       sync.Mutex
	restarts map[string][]time.Time    // resourceID -> restart timestamps, oldest first
	workers  map[workerKey][]time.Time // worker process -> restart timestamps, kept apart so they never count as the web release's
	byName   map[string][]time.Time    // container name -> restart timestamps, oldest first
	ooms     map[string][]time.Time    // resourceID -> kernel OOM kill timestamps, oldest first
	seen     map[string]bool           // container names whose first start has already been observed
	exits    map[string]containerExit  // container name -> how it last stopped, until its next start
	history  RestartHistory            // optional
	stops    StopObserver              // optional
	recorder RestartRecorder           // optional: persists each restart as a metric sample, nil in every existing test in this package
	logger   *slog.Logger
	// watchFrom is when counting began; zero means the counts are complete.
	watchFrom time.Time
}

// NewRestartTracker returns a tracker that keeps only in-memory counts until WithRecorder is called.
func NewRestartTracker() *RestartTracker {
	return &RestartTracker{
		restarts: make(map[string][]time.Time),
		workers:  make(map[workerKey][]time.Time),
		byName:   make(map[string][]time.Time),
		ooms:     make(map[string][]time.Time),
		seen:     make(map[string]bool),
		exits:    make(map[string]containerExit),
	}
}

// WithRecorder persists each counted restart, and a failed write is logged without stopping Observe.
func (t *RestartTracker) WithRecorder(recorder RestartRecorder, logger *slog.Logger) *RestartTracker {
	if logger == nil {
		logger = slog.Default()
	}
	t.recorder = recorder
	t.logger = logger
	return t
}

// WatchFrom marks when this process started counting, so earlier restarts are known to be missing.
func (t *RestartTracker) WatchFrom(at time.Time) *RestartTracker {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.watchFrom = at
	return t
}

// holds keeps a firing rule firing until one full window has been watched, since counts restart at zero.
func (t *RestartTracker) holds(r Rule, now time.Time) bool {
	if t == nil || !r.Firing {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.watchFrom.IsZero() && now.Sub(t.watchFrom) < r.RestartWindow
}

// Observe records one start event for containerName, owned by resourceID, and is safe for concurrent use.
func (t *RestartTracker) Observe(resourceID, containerName string, at time.Time) {
	t.observe(resourceID, "", containerName, at)
}

// observe is Observe with the worker process containerName runs, empty for web.
func (t *RestartTracker) observe(resourceID, process, containerName string, at time.Time) {
	t.mu.Lock()
	exit := t.exits[containerName]
	delete(t.exits, containerName)
	history := t.history
	if !t.seen[containerName] {
		t.seen[containerName] = true
		t.mu.Unlock()
		// After a control plane restart the first start looks new; a crash exit says otherwise.
		if exit.crashed() {
			t.recordHistory(history, resourceID, containerName, at, exit)
		}
		return
	}
	if process == "" {
		t.restarts[resourceID] = append(t.restarts[resourceID], at)
	} else {
		key := workerKey{resourceID, process}
		t.workers[key] = append(t.workers[key], at)
	}
	t.byName[containerName] = append(t.byName[containerName], at)
	recorder := t.recorder
	logger := t.logger
	t.mu.Unlock()
	t.recordHistory(history, resourceID, containerName, at, exit)

	// The restart metric describes the web release, and rollback decisions read it.
	if recorder == nil || process != "" {
		return
	}
	serviceName, ok := strings.CutPrefix(resourceID, "service:")
	if !ok || serviceName == "" {
		return
	}
	if err := recorder.RecordContainerRestart(context.Background(), serviceName, at); err != nil {
		logger.Error("alerting: crashloop: record restart metric failed",
			slog.String("error", err.Error()), slog.String("resource_id", resourceID))
	}
}

// Forget drops containerName's first-start mark after an intentional stop (sleep
// or suspend), so the start that brings it back is not counted as a restart.
func (t *RestartTracker) Forget(containerName string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.seen, containerName)
	delete(t.exits, containerName)
}

// CountSince returns how many restarts resourceID has had strictly
// after since. Safe for concurrent use.
func (t *RestartTracker) CountSince(resourceID string, since time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	count := 0
	for _, ts := range t.restarts[resourceID] {
		if ts.After(since) {
			count++
		}
	}
	return count
}

// CountContainersSince is CountSince for specific containers, so a release's
// watch is not charged for restarts of another release of the same service.
func (t *RestartTracker) CountContainersSince(names []string, since time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	count := 0
	for _, name := range names {
		for _, ts := range t.byName[name] {
			if ts.After(since) {
				count++
			}
		}
	}
	return count
}

// Prune drops restart records older than olderThan, so this map doesn't
// grow without bound over a long-running process. Call periodically
// (Run does this once per resync), not per-evaluation.
func (t *RestartTracker) Prune(olderThan time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for name, times := range t.byName {
		kept := times[:0]
		for _, ts := range times {
			if ts.After(olderThan) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(t.byName, name)
		} else {
			t.byName[name] = kept
		}
	}
	pruneTimes(t.ooms, olderThan)
	pruneTimes(t.workers, olderThan)
	for name, e := range t.exits {
		if !e.at.After(olderThan) {
			delete(t.exits, name)
		}
	}
	for id, times := range t.restarts {
		kept := times[:0]
		for _, ts := range times {
			if ts.After(olderThan) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(t.restarts, id)
		} else {
			t.restarts[id] = kept
		}
	}
}

// Run consumes source's events until ctx is done, re-resolving services on every resync so new services work without a restart.
func (t *RestartTracker) Run(ctx context.Context, source EventSource, services ServiceLister, resync time.Duration, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}

	events, errs := source.Events(ctx)

	var known []store.DesiredService
	refresh := func() {
		svcs, err := services.ListDesiredServices(ctx)
		if err != nil {
			logger.Error("alerting: crashloop: refresh service list failed", slog.String("error", err.Error()))
			return
		}
		known = svcs
	}
	refresh()

	ticker := time.NewTicker(resync)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			refresh()
			t.Prune(time.Now().Add(-maxRestartRetention))
		case err, ok := <-errs:
			if ok && err != nil {
				logger.Error("alerting: crashloop: event stream error", slog.String("error", err.Error()))
			}
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			switch ev.Action {
			case docker.EventStart, docker.EventOOM, docker.EventDie, docker.EventKill, docker.EventStop:
			default:
				continue
			}
			process := ""
			resourceID, ok := resolveResourceID(known, ev.ContainerName)
			if !ok {
				resourceID, process, ok = resolveWorker(known, ev.ContainerName)
			}
			if !ok {
				continue // not a container this tracker's known services own (someone else's container, or a service deleted since the last refresh)
			}
			t.observeStop(ctx, resourceID, ev)
			if ev.Action == docker.EventKill || ev.Action == docker.EventStop {
				continue
			}
			if ev.Action == docker.EventDie {
				t.noteExit(ev.ContainerName, ev.Time, ev.ExitCode, ev.HasExitCode)
				continue
			}
			if ev.Action == docker.EventOOM {
				t.noteOOM(ev.ContainerName, ev.Time)
				if process == "" {
					t.ObserveOOM(resourceID, ev.Time)
				}
				continue
			}
			t.observe(resourceID, process, ev.ContainerName, ev.Time)
		}
	}
}

// Kept generously because restart history is in-memory only and is lost on process restart anyway.
const maxRestartRetention = 24 * time.Hour

// Matches exactly, since a prefix match would make service web claim web-worker's containers.
func resolveResourceID(services []store.DesiredService, containerName string) (resourceID string, ok bool) {
	for _, svc := range services {
		suffix, hasPrefix := strings.CutPrefix(containerName, svc.Name+"-")
		if !hasPrefix {
			continue
		}
		if !isReleaseSuffix(suffix) {
			continue
		}
		return "service:" + svc.Name, true
	}
	return "", false
}

// isReleaseSuffix matches the image hash ending of a container name; replicas 1
// and up carry an extra "-rN" after it.
func isReleaseSuffix(suffix string) bool {
	hash, replica, hasReplica := strings.Cut(suffix, "-r")
	return len(hash) == containerHashLen && isHexString(hash) && (!hasReplica || isDecimal(replica))
}

func isDecimal(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isHexString(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// EvaluateCrashloop evaluates one crashloop rule with no extra debounce, since RestartWindow already requires sustained restarts.
func EvaluateCrashloop(tracker *RestartTracker, r Rule, now time.Time) Rule {
	next, _ := evaluateCrashloop(tracker, r, now)
	return next
}

// evaluateCrashloop adds a notice naming the worker when a worker process, not web, is the one looping.
func evaluateCrashloop(tracker *RestartTracker, r Rule, now time.Time) (Rule, string) {
	since := now.Add(-r.RestartWindow)
	count := tracker.CountSince(r.ResourceID, since)
	next, notice := r, ""
	if process, n := tracker.WorstWorkerSince(r.ResourceID, since); n > count {
		if count < r.RestartCountThreshold && n >= r.RestartCountThreshold {
			next.Subject = strings.TrimPrefix(r.ResourceID, "service:")
			notice = workerNotice(next.Subject, process, n, r.RestartWindow)
		}
		count = n
	}

	next.LastEvaluatedAt = &now
	v := float64(count)
	next.LastValue = &v

	return advanceState(next, r, count >= r.RestartCountThreshold || tracker.holds(r, now), 0, now), notice
}

// workerSep and releaseProcess mirror the application reconciler's container names.
const (
	workerSep      = "_p_"
	releaseProcess = "release"
)

type workerKey struct{ resourceID, process string }

// resolveWorker matches a worker container, SERVICE_p_PROCESS-HASH. Release and
// init containers exit by design and are not workers.
func resolveWorker(services []store.DesiredService, containerName string) (resourceID, process string, ok bool) {
	for _, svc := range services {
		rest, found := strings.CutPrefix(containerName, svc.Name+workerSep)
		if !found {
			continue
		}
		for i := range rest {
			if i > 0 && rest[i] == '-' && isReleaseSuffix(rest[i+1:]) {
				return "service:" + svc.Name, rest[:i], rest[:i] != releaseProcess
			}
		}
	}
	return "", "", false
}

// WorstWorkerSince returns resourceID's worker process with the most restarts after since.
func (t *RestartTracker) WorstWorkerSince(resourceID string, since time.Time) (process string, count int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, stamps := range t.workers {
		if key.resourceID != resourceID {
			continue
		}
		n := countAfter(stamps, since)
		if n > count || (n == count && n > 0 && key.process < process) {
			process, count = key.process, n
		}
	}
	return process, count
}

// worstWorkerAnyApp is WorstWorkerSince over every app.
func (t *RestartTracker) worstWorkerAnyApp(since time.Time) (resourceID, process string, count int) {
	if t == nil {
		return "", "", 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, stamps := range t.workers {
		n := countAfter(stamps, since)
		before := key.resourceID < resourceID || (key.resourceID == resourceID && key.process < process)
		if n > count || (n == count && n > 0 && before) {
			resourceID, process, count = key.resourceID, key.process, n
		}
	}
	return resourceID, process, count
}

// webCrashlooping reports whether web itself meets the rule. Auto rollback asks
// this, since a looping worker is no reason to roll the web release back.
func (t *RestartTracker) webCrashlooping(r Rule, now time.Time) bool {
	return t.CountSince(r.ResourceID, now.Add(-r.RestartWindow)) >= r.RestartCountThreshold
}

func (t *RestartTracker) workerCrashlooping(r Rule, now time.Time) bool {
	_, n := t.WorstWorkerSince(r.ResourceID, now.Add(-r.RestartWindow))
	return n >= r.RestartCountThreshold
}

func countAfter(stamps []time.Time, since time.Time) int {
	n := 0
	for _, ts := range stamps {
		if ts.After(since) {
			n++
		}
	}
	return n
}

func workerNotice(app, process string, count int, window time.Duration) string {
	return fmt.Sprintf("%s worker %s restarted %d times in %s", app, process, count, window)
}

// AutoRollbackTracker records the image each service was last auto-rolled back to, so a new bad deploy can trigger another rollback while the rule still fires.
type AutoRollbackTracker struct {
	mu     sync.Mutex
	target map[string]string // resourceID -> image last auto-rolled-back to
}

// NewAutoRollbackTracker builds an empty AutoRollbackTracker.
func NewAutoRollbackTracker() *AutoRollbackTracker {
	return &AutoRollbackTracker{target: make(map[string]string)}
}

// Reports whether resourceID was already rolled back to currentImage; a nil tracker always reports false.
func (t *AutoRollbackTracker) alreadyHandled(resourceID, currentImage string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	last, ok := t.target[resourceID]
	return ok && last == currentImage
}

// Lets Engine.Tick skip a store round trip for services that never auto-rolled back.
func (t *AutoRollbackTracker) armed(resourceID string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.target[resourceID]
	return ok
}

// record stores image as the one resourceID was most recently
// auto-rolled-back to. Safe for concurrent use.
func (t *AutoRollbackTracker) record(resourceID, image string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.target[resourceID] = image
}

// AutoRollbackStore is the narrow store surface MaybeAutoRollback needs, which *store.DB satisfies.
type AutoRollbackStore interface {
	deploy.ImageDeployStore
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	ListDeployAttempts(ctx context.Context, serviceName string) ([]store.DeployAttempt, error)
	SaveAuditEntry(ctx context.Context, e store.AuditEntry) error
}

// MaybeAutoRollback rolls resourceID back to its previous good image when opted in, and logs rather than returns failures.
// It returns the warning to notify when the release rolled back to may break against a database.
func MaybeAutoRollback(ctx context.Context, st AutoRollbackStore, nudger deploy.ReconcileNudger, tracker *AutoRollbackTracker, resourceID string, logger *slog.Logger) (warning string) {
	if logger == nil {
		logger = slog.Default()
	}

	name, ok := strings.CutPrefix(resourceID, "service:")
	if !ok || name == "" {
		return ""
	}

	svc, err := st.GetDesiredService(ctx, name)
	if err != nil {
		logger.Error("alerting: crashloop auto-rollback: load app failed", slog.String("name", name), slog.String("error", err.Error()))
		return ""
	}
	if !svc.AutoRollbackOnCrashloop {
		return ""
	}
	if tracker.alreadyHandled(resourceID, svc.Image) {
		return ""
	}

	attempts, err := st.ListDeployAttempts(ctx, name)
	if err != nil {
		logger.Error("alerting: crashloop auto-rollback: list deploy attempts failed", slog.String("name", name), slog.String("error", err.Error()))
		return ""
	}
	if newestIsAutoRollback(attempts) {
		logger.Warn("alerting: crashloop auto-rollback: release is already an automatic rollback, leaving it for an operator", slog.String("name", name), slog.String("image", svc.Image))
		return ""
	}
	image, ok := deploy.PreviousKnownGoodImage(attempts, svc.Image)
	if !ok {
		logger.Warn("alerting: crashloop auto-rollback: no older known-good image to fall back to, leaving crashloop to alert only", slog.String("name", name), slog.String("image", svc.Image))
		return ""
	}

	warning = rollbackSchemaWarning(ctx, st, *svc, attempts, image, logger)
	if _, err := deploy.TriggerImageDeploy(ctx, st, nudger, deploy.RollbackProcesses(*svc, attempts, "", image), image, store.DeployAttemptSourceAutoRollback, logger); err != nil {
		logger.Error("alerting: crashloop auto-rollback: trigger deploy failed", slog.String("name", name), slog.String("image", image), slog.String("error", err.Error()))
		return ""
	}
	tracker.record(resourceID, image)
	auditAutoRollback(ctx, st, name, svc.Image, image, "crashloop", warning, logger)
	logger.Warn("alerting: crashloop auto-rollback: rolled back to prior image", slog.String("name", name), slog.String("from_image", svc.Image), slog.String("to_image", image))
	return warning
}

// newestIsAutoRollback survives a restart, unlike the in-memory tracker: attempts are newest first.
func newestIsAutoRollback(attempts []store.DeployAttempt) bool {
	return len(attempts) > 0 && attempts[0].Source == store.DeployAttemptSourceAutoRollback
}

// auditAutoRollback records a system actor audit row for a rollback, logging rather than returning failures.
func auditAutoRollback(ctx context.Context, st AutoRollbackStore, app, fromImage, toImage, trigger, warning string, logger *slog.Logger) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		logger.Warn("alerting: auto-rollback audit id failed", slog.String("name", app), slog.String("error", err.Error()))
		return
	}
	detail := map[string]string{"app": app, "from_image": fromImage, "rolled_back_to": toImage, "why": trigger}
	if warning != "" {
		detail["database_warning"] = warning
	}
	body, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "alerting", ActorName: "alerting " + trigger, Ability: "deploy",
		Method: "POST", Path: "/api/v1/apps/" + app + "/rollback", StatusCode: 200,
		CreatedAt: store.FormatAuditTime(time.Now().UTC()), ClientKind: "system", Action: store.AuditActionAutoRollback, Detail: string(body),
	}
	if err := st.SaveAuditEntry(ctx, entry); err != nil {
		logger.Warn("alerting: auto-rollback audit write failed", slog.String("name", app), slog.String("error", err.Error()))
	}
}
