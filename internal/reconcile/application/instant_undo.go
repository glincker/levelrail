package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/store"
)

// WithInstantUndo keeps the previous release stopped instead of removing it,
// so a rollback to it only has to start it. It needs WithDrainTracker.
func WithInstantUndo(cfg instantundo.Config) Option {
	// ref: 5ebc1d2a72a1
	return func(c *Controller) { c.undo = cfg }
}

// parkedRelease is held in memory only: after a restart a parked container is
// unknown and takes the ordinary removal path.
type parkedRelease struct {
	release     string
	serving     string
	fingerprint string
	at          time.Time
	replicas    int
}

// WithInstantUndoSwitch reads the on/off switch on every pass, over the Config's.
func WithInstantUndoSwitch(enabled func(context.Context) bool) Option {
	return func(c *Controller) { c.undoSwitch = enabled }
}

func (c *Controller) undoOn() bool { return c.undo.Enabled && c.drain != nil }

func (c *Controller) readUndoSwitch(ctx context.Context) {
	if c.undoSwitch == nil {
		return
	}
	c.undo.Enabled = c.undoSwitch(ctx)
	if c.undo.Enabled || c.drain == nil {
		return
	}
	if p, ok := c.drain.parkedFor(c.serviceName); ok {
		// Kept on error, so the next pass tries again.
		if err := c.removeStoppedRelease(ctx, p.release); err != nil {
			slog.Warn("reconcile: parked release not removed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
			return
		}
	}
	// What was noted while on goes stale while off.
	c.drain.forgetUndo(c.serviceName)
}

func (c *Controller) removeStoppedRelease(ctx context.Context, release string) error {
	owned, err := c.staleContainers(ctx, nil)
	if err != nil {
		return err
	}
	return c.removeContainers(ctx, slices.DeleteFunc(owned, func(cs docker.ContainerState) bool {
		return cs.Running || releaseOf(cs.Name) != release
	}))
}

// rollingBack reports a rollback: another release still runs, and recreating
// the target cannot rerun a job or a pre-deploy hook.
func (c *Controller) rollingBack(ctx context.Context, target string, desired *store.DesiredService) bool {
	if desired.RunsToCompletion() || (desired.Hooks != nil && desired.Hooks.PreDeploy != "") {
		return false
	}
	others, err := c.staleContainers(ctx, []string{target})
	return err == nil && slices.ContainsFunc(others, func(cs docker.ContainerState) bool {
		return cs.Running && releaseOf(cs.Name) != releaseOf(target)
	})
}

// recordCreated notes the resolved env and files a container was created with.
func (c *Controller) recordCreated(container, fingerprint string) {
	if !c.undoOn() {
		return
	}
	t := c.drain
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.created == nil {
		t.created = map[string]map[string]string{}
	}
	if t.created[c.serviceName] == nil {
		t.created[c.serviceName] = map[string]string{}
	}
	t.created[c.serviceName][container] = fingerprint
}

func (t *DrainTracker) createdAs(service, container string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.created[service][container]
}

func (t *DrainTracker) forgetUndo(service string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.parked, service)
	delete(t.prints, service)
	delete(t.created, service)
}

func (t *DrainTracker) parkedFor(service string) (parkedRelease, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p, ok := t.parked[service]
	return p, ok
}

func (t *DrainTracker) setParked(service string, p parkedRelease) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.parked == nil {
		t.parked = map[string]parkedRelease{}
	}
	t.parked[service] = p
}

func (t *DrainTracker) forgetParked(service string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.parked, service)
}

// recordPrint notes the config a release served with and drops releases
// that can no longer be parked.
func (t *DrainTracker) recordPrint(service, release, configPrint string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.prints == nil {
		t.prints = map[string]map[string]string{}
	}
	m := t.prints[service]
	if m == nil {
		m = map[string]string{}
		t.prints[service] = m
	}
	m[release] = configPrint
	for r := range m {
		if r != release && r != t.replaced[service] {
			delete(m, r)
		}
	}
	for name := range t.created[service] {
		if r := releaseOf(name); r != release && r != t.replaced[service] {
			delete(t.created[service], name)
		}
	}
}

func (t *DrainTracker) printOf(service, release string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.prints[service][release]
}

// undoFingerprint hashes the desired config apart from what names the image,
// which the container name already carries. Empty means unknown.
func undoFingerprint(desired *store.DesiredService) string {
	cp := *desired
	cp.Image, cp.ImageID, cp.ImageIDRef, cp.Icon, cp.RollbackNote = "", "", "", "", ""
	cp.Rev, cp.CheckRev, cp.SkipRelease, cp.ProcessUpdate = 0, false, false, nil
	b, err := json.Marshal(cp)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// undoFacts reports false when a fact could not be read.
func (c *Controller) undoFacts(ctx context.Context, desired *store.DesiredService) (instantundo.App, instantundo.Data, bool) {
	streams, err := c.streamHostPorts(ctx, desired.Name)
	if err != nil {
		return instantundo.App{}, instantundo.Data{}, false
	}
	app := undoApp(desired)
	app.Spread = c.replicaIndexes.set || c.gateOn
	app.FixedHostPorts = app.FixedHostPorts || len(streams) > 0
	app.StopFirst = desired.Strategy == strategyRecreate || c.planHandoff(ctx, desired).stopFirst()
	return app, undoData(desired), true
}

// undoApp is the part of the app facts the desired config alone decides.
func undoApp(desired *store.DesiredService) instantundo.App {
	writable := 0
	for _, v := range desired.Volumes {
		if !v.ReadOnly {
			writable++
		}
	}
	for _, m := range desired.BindMounts {
		if !m.ReadOnly {
			writable++
		}
	}
	return instantundo.App{
		CanPause:         true,
		Stopped:          desired.Suspended,
		Routed:           desired.Port > 0,
		RunToCompletion:  desired.RunsToCompletion(),
		FixedHostPorts:   desired.HostPort != nil || len(desired.PublishedPorts) > 0,
		WritableVolumes:  writable,
		SidecarsOrEgress: len(desired.Sidecars) > 0 || desired.Egress != nil,
	}
}

// undoData: nothing here reads a schema, so only an app with no database is known to be safe.
func undoData(desired *store.DesiredService) instantundo.Data {
	data := instantundo.Data{PreDeployHook: desired.Hooks != nil && desired.Hooks.PreDeploy != ""}
	if !data.PreDeployHook && len(desired.DatabaseEnv) == 0 && desired.DatabaseAttachment == nil {
		data.SchemaVerdict = dbschema.VerdictNone
	}
	return data
}

// ignoreMemory drops the memory refusals: they guard a frozen process, and a
// parked release here is stopped.
func ignoreMemory(refusals []instantundo.Refusal) []instantundo.Refusal {
	return slices.DeleteFunc(refusals, func(r instantundo.Refusal) bool {
		switch r.Code {
		case instantundo.CodeMemoryUnknown, instantundo.CodeNoSwap, instantundo.CodeSwapFull, instantundo.CodeLowMemory:
			return true
		}
		return false
	})
}

// retire removes due, except for the one previous release instant undo keeps.
func (c *Controller) retire(ctx context.Context, targets []string, desired *store.DesiredService, due []docker.ContainerState) error {
	if !c.undoOn() {
		return c.removeContainers(ctx, due)
	}
	if len(targets) == 0 {
		c.drain.forgetParked(c.serviceName)
		return c.removeContainers(ctx, due)
	}
	current := releaseOf(targets[0])
	c.drain.recordPrint(c.serviceName, current, undoFingerprint(desired))

	keep := ""
	if p, ok := c.drain.parkedFor(c.serviceName); ok {
		superseded := current != p.release && current != p.serving
		r := instantundo.Release{ID: p.release, ParkedAt: p.at}
		if current != p.release && len(instantundo.CheckKeep(c.undo, r, instantundo.Memory{}, superseded, c.clock())) == 0 {
			keep = p.release
		} else {
			c.drain.forgetParked(c.serviceName)
		}
	}
	if keep == "" {
		keep = c.park(ctx, targets, desired, due)
	}
	if keep == "" {
		return c.removeContainers(ctx, due)
	}
	rest := slices.DeleteFunc(slices.Clone(due), func(cs docker.ContainerState) bool {
		// A parked release already stopped is listed as running until the next pass.
		return releaseOf(cs.Name) == keep
	})
	return c.removeContainers(ctx, rest)
}

// park stops the release that served before this one and returns it, or ""
// to leave everything due for removal.
func (c *Controller) park(ctx context.Context, targets []string, desired *store.DesiredService, due []docker.ContainerState) string {
	current, previous := releaseOf(targets[0]), c.drain.previous(c.serviceName)
	if previous == "" || previous == current {
		return ""
	}
	var old []docker.ContainerState
	for _, cs := range due {
		if releaseOf(cs.Name) != previous {
			continue
		}
		if !cs.Running {
			return ""
		}
		old = append(old, cs)
	}
	configPrint := c.drain.printOf(c.serviceName, previous)
	if len(old) == 0 || configPrint == "" {
		return ""
	}
	app, data, ok := c.undoFacts(ctx, desired)
	// Parking what could never be swapped back would only hold disk.
	if !ok || data.SchemaVerdict == "" {
		return ""
	}
	r := instantundo.Release{ID: previous, Replicas: len(old), Wanted: len(targets), Drained: true}
	if len(ignoreMemory(instantundo.CheckPark(c.undo, app, data, &r, instantundo.Memory{}))) > 0 {
		return ""
	}
	for _, cs := range old {
		c.thawForStop(ctx, cs)
		if err := c.stopContainer(ctx, cs.ID); err != nil {
			return ""
		}
	}
	c.restartBackoff.noteIdled(old)
	c.drain.setParked(c.serviceName, parkedRelease{
		release: previous, serving: current, fingerprint: configPrint, at: c.clock(), replicas: len(old),
	})
	return previous
}

// swapParked decides whether a stopped container may be started as it is. A
// parked one that fails the checks, or an unrecorded one in a rollback, is
// removed so the ordinary path recreates it. The bool reports a checked swap.
func (c *Controller) swapParked(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService) (*docker.ContainerState, bool) {
	if !c.undoOn() || state == nil || state.Running {
		return state, false
	}
	made := c.drain.createdAs(c.serviceName, state.Name)
	p, parked := c.drain.parkedFor(c.serviceName)
	parked = parked && p.release == releaseOf(target)
	switch {
	case made == "":
		// A park lost to a restart looks like any other stopped container.
		if !c.rollingBack(ctx, target, desired) {
			return state, false
		}
	case !parked:
		return state, false
	case c.mayStartParked(ctx, p, made, desired):
		return state, true
	}
	// Without the released settings it could not be created again.
	if c.releasedErr != nil {
		return state, false
	}
	if err := c.removeContainer(ctx, state.ID); err != nil {
		return state, false
	}
	return nil, false
}

func (c *Controller) mayStartParked(ctx context.Context, p parkedRelease, made string, desired *store.DesiredService) bool {
	app, data, ok := c.undoFacts(ctx, desired)
	if !ok {
		return false
	}
	wanted := max(len(c.spreadTargets), 1)
	r := instantundo.Release{ID: p.release, ParkedAt: p.at, Replicas: p.replicas, Wanted: wanted, Paused: true, Drained: true, Fingerprint: p.fingerprint}
	want := instantundo.Rollback{Target: p.release, Fingerprint: undoFingerprint(desired)}
	if len(ignoreMemory(instantundo.CheckSwap(c.undo, app, data, &r, want, instantundo.Memory{}, c.clock()))) > 0 {
		return false
	}
	// A rotated secret or shared value leaves the desired config unchanged.
	now, err := c.napResolved(ctx, desired)
	return err == nil && now == made
}

// withoutParked hides the parked containers from rollout accounting, which
// would otherwise count or remove them as leftovers.
func (c *Controller) withoutParked(stale []docker.ContainerState) []docker.ContainerState {
	if !c.undoOn() {
		return stale
	}
	p, ok := c.drain.parkedFor(c.serviceName)
	if !ok {
		return stale
	}
	return slices.DeleteFunc(stale, func(cs docker.ContainerState) bool {
		return !cs.Running && releaseOf(cs.Name) == p.release
	})
}

// dropParked ends the park ahead of a suspend or a recreate rollout, neither
// of which keeps one: it removes the parked containers and returns the rest.
func (c *Controller) dropParked(ctx context.Context, owned []docker.ContainerState) ([]docker.ContainerState, error) {
	if !c.undoOn() {
		return owned, nil
	}
	rest := c.withoutParked(slices.Clone(owned))
	if len(rest) == len(owned) {
		c.drain.forgetParked(c.serviceName)
		return owned, nil
	}
	parked := slices.DeleteFunc(slices.Clone(owned), func(cs docker.ContainerState) bool {
		return slices.ContainsFunc(rest, func(r docker.ContainerState) bool { return r.ID == cs.ID })
	})
	if err := c.removeContainers(ctx, parked); err != nil {
		return owned, err
	}
	c.drain.forgetParked(c.serviceName)
	return rest, nil
}
