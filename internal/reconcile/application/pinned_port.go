package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultPinnedPortRetry  = 5 * time.Minute
	reasonPinnedPortWait    = "PinnedPortHandoffBackoff"
	reasonPinnedPortUnbound = "PinnedPortNotPublished"
)

// pinnedPortBackoffError means a failed handoff is still inside its retry
// delay, so the previous release was left serving.
type pinnedPortBackoffError struct {
	port  int
	until time.Time
	hook  error // the pre-deploy failure that started the delay, nil for other failures
}

func (e *pinnedPortBackoffError) Error() string {
	if e.hook != nil {
		return fmt.Sprintf("%v; the previous release keeps serving, next attempt after %s", e.hook, e.until.UTC().Format(time.RFC3339))
	}
	if e.port == 0 {
		return fmt.Sprintf("the last deploy failed while taking over from the running release, which was restored and keeps serving; next attempt after %s",
			e.until.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("the last deploy failed while taking over pinned host port %d, the previous release was restored and keeps serving; next attempt after %s",
		e.port, e.until.UTC().Format(time.RFC3339))
}

// WithPinnedPortRetry sets how long a failed pinned-port handoff waits
// before the next attempt. Every attempt stops the serving release, so
// retrying a broken image each pass would repeat the outage.
func WithPinnedPortRetry(d time.Duration) Option {
	return func(ctrl *Controller) { ctrl.pinnedPortRetry = d }
}

func (c *Controller) effectivePinnedPortRetry() time.Duration {
	if c.pinnedPortRetry > 0 {
		return c.pinnedPortRetry
	}
	return defaultPinnedPortRetry
}

// pinnedPortUnbound reports a running container Docker started without
// publishing the pinned host port, which a failed first start can leave
// behind. Nothing listens on the port, yet the container looks healthy.
func pinnedPortUnbound(state *docker.ContainerState, desired *store.DesiredService) bool {
	if desired.HostPort == nil || desired.Port == 0 || state == nil || !state.Running {
		return false
	}
	for _, p := range state.Ports {
		if p.HostPort == *desired.HostPort && bindingProtocol(p) == store.PortProtocolTCP {
			return false
		}
	}
	return true
}

// handoffPlan is what a takeover must free before the next release starts.
type handoffPlan struct {
	pinned    []store.PublishedPort
	streams   map[int]bool
	exclusive bool
	// address means a fixed IPv4 address only one running container can hold.
	address bool
}

func (h handoffPlan) stopFirst() bool {
	return len(h.pinned) > 0 || len(h.streams) > 0 || h.exclusive || h.address
}

func (c *Controller) planHandoff(ctx context.Context, desired *store.DesiredService) handoffPlan {
	pinned := pinnedHostPorts(desired)
	// A stream listener binds its host port in ingress, so a previous
	// release still publishing it must stop first.
	streams, _ := c.streamHostPorts(ctx, desired.Name)
	return handoffPlan{pinned: pinned, streams: streams, exclusive: c.holdsExclusiveData(ctx, desired),
		address: desired.Runtime.HasStaticAddress()}
}

// rolloutBudgetError means an explicit rollout budget forbids taking the
// only replica down, so the serving release was left untouched.
type rolloutBudgetError struct{ floor int }

func (e *rolloutBudgetError) Error() string {
	return fmt.Sprintf("the release holds a host port, a fixed network address or single-writer data, so a deploy must stop it first, but the app's rollout budget keeps at least %d replica(s) available; relax max_unavailable or min_available to allow the short outage", e.floor)
}

const reasonRolloutBudget = "RolloutBudgetForbidsStopFirst"

// stopFirstFloor is the replicas an explicit per-app rollout policy keeps
// available. Env defaults never count: they are not a promise made for
// this app.
func (c *Controller) stopFirstFloor(ctx context.Context) int {
	src, ok := c.store.(RolloutPolicySource)
	if !ok {
		return 0
	}
	p, found, err := src.GetRolloutPolicy(ctx, c.serviceName)
	if err != nil || !found {
		return 0
	}
	return RolloutFloor(p)
}

// RolloutFloor is the floor a stored policy sets; above 0 a stop-first deploy is refused.
func RolloutFloor(p store.RolloutPolicy) int {
	pol := rolloutpolicy.Policy{MaxSurge: p.MaxSurge, MaxUnavailable: p.MaxUnavailable, MinAvailable: p.MinAvailable}
	res := rolloutpolicy.Resolve(pol, rolloutpolicy.OSEnv, 1)
	floor := 0
	if pol.MinAvailable != "" {
		floor = res.MinAvailable
	}
	if pol.MaxUnavailable != "" {
		floor = max(floor, 1-res.MaxUnavailable)
	}
	return floor
}

// HandoffBackoff remembers failed stop-first handoffs. Controllers are rebuilt
// every pass, so one instance is shared, see WithHandoffBackoff.
type HandoffBackoff struct {
	mu    sync.Mutex
	until map[string]time.Time // target name to the time its next handoff may run
	hooks map[string]error     // target name to the pre-deploy failure behind that delay
}

// NewHandoffBackoff builds an empty tracker.
func NewHandoffBackoff() *HandoffBackoff {
	return &HandoffBackoff{until: map[string]time.Time{}, hooks: map[string]error{}}
}

// WithHandoffBackoff shares one failed-handoff tracker across every controller
// a caller builds; nil keeps the controller's own.
func WithHandoffBackoff(b *HandoffBackoff) Option {
	return func(ctrl *Controller) {
		if b != nil {
			ctrl.handoffBackoff = b
		}
	}
}

func (b *HandoffBackoff) set(target string, until time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.until[target] = until
	delete(b.hooks, target)
}

// noteHookBackoff keeps cause as the reported reason while target's delay lasts.
func (c *Controller) noteHookBackoff(target string, cause error) {
	b := c.handoffBackoff
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.until[target]; ok {
		b.hooks[target] = cause
	}
}

func (c *Controller) hookBackoffCause(target string) error {
	c.handoffBackoff.mu.Lock()
	defer c.handoffBackoff.mu.Unlock()
	return c.handoffBackoff.hooks[target]
}

func (c *Controller) handoffBlockedUntil(target string) (time.Time, bool) {
	b := c.handoffBackoff
	b.mu.Lock()
	defer b.mu.Unlock()
	until, ok := b.until[target]
	if ok && !time.Now().Before(until) {
		delete(b.until, target)
		delete(b.hooks, target)
		return until, false
	}
	return until, ok
}

func (c *Controller) noteHandoffFailed(target string) {
	c.handoffBackoff.set(target, time.Now().Add(c.effectivePinnedPortRetry()))
}

func (c *Controller) clearHandoffFailed(target string) {
	c.handoffBackoff.mu.Lock()
	defer c.handoffBackoff.mu.Unlock()
	delete(c.handoffBackoff.until, target)
	delete(c.handoffBackoff.hooks, target)
}

// releasePinnedPort stops the running containers of this service that hold
// the pinned host port target needs. A pinned port cannot be bound twice,
// so blue-green overlap is impossible: the old release is stopped (not
// removed) so a failed deploy can restore it.
func (c *Controller) releasePinnedPort(ctx context.Context, target string, desired *store.DesiredService) ([]docker.ContainerState, error) {
	plan := c.planHandoff(ctx, desired)
	if !plan.stopFirst() {
		return nil, nil
	}
	if until, blocked := c.handoffBlockedUntil(target); blocked {
		port := 0
		if len(plan.pinned) > 0 {
			port = plan.pinned[0].HostPort
		}
		return nil, &pinnedPortBackoffError{port: port, until: until, hook: c.hookBackoffCause(target)}
	}
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return nil, fmt.Errorf("list containers holding the host ports or data of %s: %w", c.serviceName, err)
	}
	var toStop []docker.ContainerState
	for _, cs := range all {
		if cs.Name == target || !cs.Running || !ownsContainer(c.serviceName, cs.Name) || !c.ownsInstance(cs) {
			continue
		}
		if !plan.exclusive && !plan.address && !holdsAnyHostPort(cs, plan.pinned) && !holdsStreamHostPort(cs, plan.streams) {
			continue
		}
		toStop = append(toStop, cs)
	}
	if len(toStop) == 0 {
		return nil, nil
	}
	if floor := c.stopFirstFloor(ctx); floor > 0 {
		return nil, &rolloutBudgetError{floor: floor}
	}
	// A refused network must not take the serving release down first.
	if err := c.ensureUserNetworks(ctx, desired); err != nil {
		return nil, err
	}
	if plan.exclusive {
		// Fail on a broken volume or missing host path before the serving release is stopped, not after.
		for _, v := range desired.Volumes {
			if err := docker.EnsureVolumeFor(ctx, c.runtime, v.Name, volumeOwnerFor(desired, v)); err != nil {
				return nil, fmt.Errorf("ensure volume %q: %w", v.Name, err)
			}
		}
		if _, err := c.ensureShares(ctx, desired); err != nil {
			return nil, err
		}
		if err := c.checkBindSources(desired); err != nil {
			return nil, err
		}
	}
	goBackTo, err := c.lastGood(ctx, target, toStop, all)
	if err != nil {
		return nil, err
	}
	if err := c.recordReleased(ctx, goBackTo); err != nil {
		return nil, err
	}
	if desired.Replicas <= 1 {
		defer c.holdRequests(ctx)()
	}
	var stopped []docker.ContainerState
	for _, cs := range toStop {
		if err := c.stopContainer(ctx, cs.ID); err != nil {
			_ = c.restoreReleased(ctx, stopped)
			return nil, fmt.Errorf("stop %q to free its host ports or data volume: %w", cs.Name, err)
		}
		stopped = append(stopped, cs)
	}
	return goBackTo, nil
}

// checkBindSources fails before a stop when a writable bind source is
// missing on this node, as a missing volume would. Remote nodes are not
// visible from here and are left to the create step.
func (c *Controller) checkBindSources(desired *store.DesiredService) error {
	local := ""
	if c.meshDB != nil {
		local = c.meshDB.LocalNodeID
	}
	if !SameNode(desired.NodeID, "", local) {
		return nil
	}
	for _, m := range desired.BindMounts {
		if m.ReadOnly || socketPath(m.HostPath) {
			continue
		}
		if _, err := os.Stat(m.HostPath); err != nil {
			return fmt.Errorf("bind mount source %q is not usable, the previous release was left running: %w", m.HostPath, err)
		}
	}
	return nil
}

// socketPath reports a unix socket bind, which shares a daemon rather than data.
func socketPath(p string) bool {
	return strings.HasSuffix(path.Clean(p), ".sock")
}

// writableData reports persistent storage a second writer could corrupt:
// a named volume, or a writable bind that is not a socket. Read-only
// binds (config, certs) are safe to share.
func writableData(desired *store.DesiredService) bool {
	for _, v := range desired.Volumes {
		if !v.ReadOnly {
			return true
		}
	}
	for _, m := range desired.BindMounts {
		if !m.ReadOnly && !socketPath(m.HostPath) {
			return true
		}
	}
	return false
}

// holdsExclusiveData is the stop-first rule for single-writer data: one
// replica with writable storage stops the old release before the new one
// starts, since two writers on one volume corrupt stores that lock or
// journal it (KRaft logs, databases). The service's own volume_overlap
// choice wins, then deploy.stop_first_default (on when unset). Stateless
// services keep the overlap.
func (c *Controller) holdsExclusiveData(ctx context.Context, desired *store.DesiredService) bool {
	if desired.Replicas <= 1 && writableData(desired) && desired.Runtime != nil && desired.Runtime.VolumeOverlap != nil && *desired.Runtime.VolumeOverlap {
		c.warnStatefulOverlap(desired)
	}
	return exclusiveData(desired, func() bool { return c.stopFirstDefault == nil || c.stopFirstDefault(ctx) })
}

func exclusiveData(desired *store.DesiredService, stopFirstDefault func() bool) bool {
	if desired.Replicas > 1 || !writableData(desired) {
		return false
	}
	if desired.Runtime != nil && desired.Runtime.VolumeOverlap != nil {
		return !*desired.Runtime.VolumeOverlap
	}
	return stopFirstDefault()
}

// Causes a deploy stops the serving release before the next one starts.
const (
	StopFirstRecreate = "recreate"
	StopFirstPort     = "port"
	StopFirstVolume   = "volume"
	StopFirstAddress  = "address"
)

// StopFirstCause says why deploying desired pauses it, "" when releases overlap.
func StopFirstCause(desired *store.DesiredService, stopFirstDefault bool) string {
	switch {
	case desired.Strategy == strategyRecreate:
		return StopFirstRecreate
	case len(pinnedHostPorts(desired)) > 0:
		return StopFirstPort
	case desired.Runtime.HasStaticAddress():
		return StopFirstAddress
	case exclusiveData(desired, func() bool { return stopFirstDefault }):
		return StopFirstVolume
	}
	return ""
}

// WithStopFirstDefault wires deploy.stop_first_default; unset keeps the safe stop-first default.
func WithStopFirstDefault(on func(context.Context) bool) Option {
	return func(ctrl *Controller) { ctrl.stopFirstDefault = on }
}

// statefulImageNames are image names of databases and brokers, matched on
// the last path segment. Best effort: a custom image can still hide one.
var statefulImageNames = map[string]bool{
	"postgres": true, "postgis": true, "mysql": true, "mariadb": true, "mongo": true, "mongodb": true,
	"redis": true, "valkey": true, "keydb": true, "memcached": true, "clickhouse": true, "cassandra": true,
	"couchdb": true, "influxdb": true, "timescaledb": true, "cockroach": true, "etcd": true,
	"kafka": true, "redpanda": true, "rabbitmq": true, "nats": true, "zookeeper": true, "pulsar": true,
}

func looksStateful(image string) bool {
	name := path.Base(image)
	name, _, _ = strings.Cut(name, "@")
	name, _, _ = strings.Cut(name, ":")
	name = strings.ToLower(name)
	return statefulImageNames[name] || statefulImageNames[strings.TrimSuffix(name, "-server")]
}

// warnStatefulOverlap tells the operator that a database or broker was set to overlap, once per
// service so a retry loop cannot flood the timeline. The choice itself is honoured.
func (c *Controller) warnStatefulOverlap(desired *store.DesiredService) {
	if !looksStateful(desired.Image) || !c.overlapWarned.CompareAndSwap(false, true) {
		return
	}
	slog.Warn("deploy: volume overlap is on for an image that looks like a database or broker, two writers may corrupt its data",
		slog.String("service", c.serviceName), slog.String("image", desired.Image), slog.String("event", store.AppEventVolumeOverlapStateful))
	adder, ok := c.store.(appEventAdder)
	if !ok {
		return
	}
	ev := store.AppEvent{
		AppName: c.serviceName,
		Kind:    store.AppEventVolumeOverlapStateful,
		Actor:   "reconciler",
		Title:   "Volume overlap is on for a database or broker image",
		Detail:  "Old and new releases will share the volume during a deploy. Remove volume_overlap unless this image tolerates two writers.",
	}
	if err := adder.AddAppEvent(context.Background(), ev); err != nil {
		slog.Warn("reconcile: record volume overlap event failed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

func holdsStreamHostPort(cs docker.ContainerState, ports map[int]bool) bool {
	for _, p := range cs.Ports {
		if ports[p.HostPort] && bindingProtocol(p) == store.PortProtocolTCP {
			return true
		}
	}
	return false
}

// pinnedHostPorts lists every fixed host port desired binds: the pinned
// main tcp port plus each published port. None can be bound twice.
func pinnedHostPorts(desired *store.DesiredService) []store.PublishedPort {
	var out []store.PublishedPort
	if desired.HostPort != nil && desired.Port != 0 {
		out = append(out, store.PublishedPort{ContainerPort: desired.Port, HostPort: *desired.HostPort, Protocol: store.PortProtocolTCP})
	}
	return append(out, desired.PublishedPorts...)
}

func holdsAnyHostPort(cs docker.ContainerState, pinned []store.PublishedPort) bool {
	for _, p := range cs.Ports {
		for _, want := range pinned {
			if p.HostPort == want.HostPort && bindingProtocol(p) == want.EffectiveProtocol() {
				return true
			}
		}
	}
	return false
}

func bindingProtocol(p docker.PortBinding) string {
	if p.Protocol == "" {
		return store.PortProtocolTCP
	}
	return p.Protocol
}

func holdsHostPort(cs docker.ContainerState, port int) bool {
	for _, p := range cs.Ports {
		if p.HostPort == port {
			return true
		}
	}
	return false
}

// restoreReleased starts released again, returning the first failure: a
// previous release that cannot come back must reach the operator.
// Only a one-shot is left stopped, since a start would run its finished work again.
func (c *Controller) restoreReleased(ctx context.Context, released []docker.ContainerState) error {
	if c.passIsOneShot() {
		return nil
	}
	var first error
	for _, cs := range released {
		if err := c.mayRestore(ctx, &cs); err != nil {
			if first == nil {
				first = fmt.Errorf("restart previous release %q: %w", cs.Name, err)
			}
			continue
		}
		if err := c.startContainer(ctx, cs.ID); err != nil && first == nil {
			first = fmt.Errorf("restart previous release %q: %w", cs.Name, err)
		}
	}
	return first
}

// passIsOneShot reports whether this pass deploys a service that runs to completion.
func (c *Controller) passIsOneShot() bool {
	return c.spreadDesired != nil && c.spreadDesired.RunsToCompletion()
}

// abortHandoff undoes a failed pinned-port takeover: the new container is
// removed (it holds the port), the stopped releases are started again and
// the next attempt is delayed. cause is returned, joined with any restore
// failure.
func (c *Controller) abortHandoff(ctx context.Context, target string, released []docker.ContainerState, cause error) error {
	if len(released) == 0 {
		// Stopped, not removed: a failed candidate must not stay Up, and the
		// exited container keeps its output for the log collector.
		if state, err := c.runtime.InspectByName(ctx, target); err == nil && state != nil {
			c.parkFailedCandidate(ctx, state)
		}
		return cause
	}
	if state, err := c.runtime.InspectByName(ctx, target); err == nil && state != nil {
		if c.releasedErr != nil {
			// It could not be created again, so it only gives way.
			c.parkFailedCandidate(ctx, state)
		} else {
			_ = c.stopContainer(ctx, state.ID)
			_ = c.removeContainer(ctx, state.ID)
		}
	}
	if !c.passIsOneShot() {
		// Before the retry delay, which would also hold back the next try to restore.
		if err := c.gaveWay(ctx, target); err != nil {
			return fmt.Errorf("%w (%w)", cause, err)
		}
	}
	c.noteHandoffFailed(target)
	if c.passIsOneShot() {
		return fmt.Errorf("%w (retrying after %s)", cause, c.effectivePinnedPortRetry())
	}
	if err := c.restoreReleased(ctx, released); err != nil {
		return fmt.Errorf("%w (and the previous release could not be restored: %w)", cause, err)
	}
	return fmt.Errorf("%w (previous release restored, retrying after %s)", cause, c.effectivePinnedPortRetry())
}

// parkFailedCandidate stops a failed candidate and turns its Docker restart policy off, so a
// policy of unless-stopped or always cannot bring it back between passes or after a daemon restart.
func (c *Controller) parkFailedCandidate(ctx context.Context, state *docker.ContainerState) {
	if syncer, ok := c.runtime.(docker.RestartPolicySyncer); ok {
		_, _ = syncer.SyncRestartPolicy(ctx, state.ID, "no")
	}
	// Cleared so the next sweep restores the desired policy once the container is released.
	c.policySwept.Delete(state.ID)
	if err := c.stopContainer(ctx, state.ID); err != nil {
		slog.Warn("reconcile: could not stop a parked container, retrying next pass", slog.String("container", state.Name), slog.String("error", err.Error()))
	}
}

// dockerRestartLoop quarantines a running container that Docker's own restart policy keeps cycling,
// stopping it and turning that policy off so the daemon cannot bring it back.
func (c *Controller) dockerRestartLoop(ctx context.Context, name string, state *docker.ContainerState) (bool, int) {
	// A held container that is running means an earlier stop failed or the hold was restored at boot.
	if held, restarts := c.restartBackoff.Quarantined(name); held {
		c.parkFailedCandidate(ctx, state)
		return true, restarts
	}
	inspector, ok := c.runtime.(docker.ExitStateInspector)
	if !ok {
		return false, 0
	}
	es, err := inspector.InspectExitState(ctx, name)
	if err != nil || es == nil {
		return false, 0
	}
	if !c.restartBackoff.ObserveDockerRestarts(name, es.RestartCount, time.Now()) {
		return false, 0
	}
	c.parkFailedCandidate(ctx, state)
	_, restarts := c.restartBackoff.Quarantined(name)
	return true, restarts
}

// requiredSecretError is a declared required secret with no stored value.
type requiredSecretError struct{ name string }

func (e *requiredSecretError) Error() string {
	return fmt.Sprintf("env var %q is required but no secret value has been set for it yet, set one and redeploy", e.name)
}

const reasonRequiredSecretMissing = "RequiredSecretMissing"

// reasonSecretResolveFailed marks a create blocked because an external secret
// reference could not be read. The wrapped error names the reference and
// connection, never a value.
const reasonSecretResolveFailed = "SecretResolveFailed"

type secretResolveError struct{ err error }

func (e *secretResolveError) Error() string { return e.err.Error() }
func (e *secretResolveError) Unwrap() error { return e.err }

func createFailureReason(err error) string {
	if isBuiltImageMissing(err) {
		return ReasonBuiltImageMissing
	}
	var remote *publishedPortsRemoteError
	if errors.As(err, &remote) {
		return ReasonPublishedPortsRemoteNode
	}
	var missing *requiredSecretError
	if errors.As(err, &missing) {
		return reasonRequiredSecretMissing
	}
	var unresolved *secretResolveError
	if errors.As(err, &unresolved) {
		return reasonSecretResolveFailed
	}
	var exhausted *docker.PoolExhaustedError
	if errors.As(err, &exhausted) {
		return reasonNetworkPoolExhausted
	}
	var network *userNetworkError
	if errors.As(err, &network) {
		return reasonUserNetworkFailed
	}
	return "CreateFailed"
}

const reasonNetworkPoolExhausted = "NetworkPoolExhausted"
