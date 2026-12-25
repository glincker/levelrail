package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// NapStore keeps where each service is in a nap. *store.DB satisfies it.
type NapStore interface {
	GetNapState(ctx context.Context, serviceName string) (string, error)
	SwapNapState(ctx context.Context, serviceName, from, to string) (bool, error)
}

// napRuntime is a runtime that can freeze containers; remote agents cannot.
type napRuntime interface {
	PauseContainer(ctx context.Context, id string) error
	UnpauseContainer(ctx context.Context, id string) error
	CanPause(ctx context.Context) bool
}

// WithNapReclaim runs after every replica of a nap is paused.
func WithNapReclaim(reclaim func(ctx context.Context, app string, containerIDs []string)) Option {
	return func(c *Controller) { c.napReclaim = reclaim }
}

// defaultNapEnvRetry applies when no setting is wired.
const defaultNapEnvRetry = time.Minute

// First failed env resolve per napped service; controllers are rebuilt each pass.
var napEnvFailures sync.Map

type napEnvFailure struct {
	state string
	since time.Time
}

// WithNapEnvRetry bounds how long a wake retries an env error before replacing the paused containers.
func WithNapEnvRetry(window func(context.Context) time.Duration) Option {
	return func(c *Controller) { c.napEnvRetry = window }
}

// retryNapEnv reports whether a wake should stay paused and try the env again.
func (c *Controller) retryNapEnv(ctx context.Context, state string) bool {
	window := defaultNapEnvRetry
	if c.napEnvRetry != nil {
		if w := c.napEnvRetry(ctx); w > 0 {
			window = w
		}
	}
	key := napEnvKey{c.napStore, c.serviceName}
	v, _ := napEnvFailures.LoadOrStore(key, napEnvFailure{state, time.Now()})
	f, _ := v.(napEnvFailure)
	if f.state != state {
		napEnvFailures.Store(key, napEnvFailure{state, time.Now()})
		return true
	}
	return time.Since(f.since) < window
}

// The store is part of the key so separate instances in one process do not share a window.
type napEnvKey struct {
	store NapStore
	name  string
}

var errNapChanged = errors.New("nap state changed during the pass")

func (c *Controller) napState(ctx context.Context) (string, error) {
	// ref: e7cf6c89e833
	if c.napStore == nil {
		return "", nil
	}
	return c.napStore.GetNapState(ctx, c.serviceName)
}

func (c *Controller) swapNap(ctx context.Context, from, to string) error {
	ok, err := c.napStore.SwapNapState(ctx, c.serviceName, from, to)
	if err == nil && !ok {
		err = errNapChanged
	}
	return err
}

// holdNap keeps a suspended service's containers paused while its nap stays
// valid. It returns the names to keep; none means remove them all (deep sleep).
func (c *Controller) holdNap(ctx context.Context, desired *store.DesiredService, owned []docker.ContainerState, sidecars int) ([]string, string, error) {
	state, err := c.napState(ctx)
	if err != nil || state == "" {
		return nil, "", err
	}
	if c.releasedErr != nil && strings.HasPrefix(state, store.NapNappedPrefix) {
		// The saved settings say nothing about these containers, and once removed they could not be created again.
		var paused []string
		for _, s := range owned {
			if s.Paused {
				paused = append(paused, s.Name)
			}
		}
		if paused != nil {
			return paused, "", nil
		}
	}
	names, why, err := c.advanceNap(ctx, desired, owned, sidecars, state)
	if err != nil || names != nil {
		return names, "", err
	}
	if state != store.NapDrop {
		c.logNap("nap fell back to deep sleep", why)
		if err := c.swapNap(ctx, state, store.NapDrop); err != nil {
			return nil, "", err
		}
	}
	// Cleared by the caller once the containers are gone.
	return nil, store.NapDrop, nil
}

func (c *Controller) logNap(msg, why string) {
	slog.Info("application: "+msg, slog.String("app", c.serviceName), slog.String("reason", why))
}

// advanceNap pauses or verifies the replicas. No names and no error means this
// nap cannot be kept; why says which rule ended it.
func (c *Controller) advanceNap(ctx context.Context, desired *store.DesiredService, owned []docker.ContainerState, sidecars int, state string) ([]string, string, error) {
	if state == store.NapDrop {
		return nil, "stopped", nil
	}
	rt, ok := c.runtime.(napRuntime)
	if !ok || !rt.CanPause(ctx) {
		return nil, "this node cannot pause containers", nil
	}
	why, err := c.napBlocker(ctx, desired, sidecars)
	if err != nil {
		// A finished nap keeps its containers and retries: a failed read is no reason to drop it.
		if strings.HasPrefix(state, store.NapNappedPrefix) {
			return nil, "", fmt.Errorf("check nap blockers: %w", err)
		}
		// Unknown blockers must not leave containers up under a stopped app.
		why = "blockers could not be checked: " + err.Error()
	}
	if why != "" {
		return nil, why, nil
	}
	targets, ok := c.napTargets(desired, owned)
	if !ok {
		return nil, "a replica is missing or replaced", nil
	}
	static := staticFingerprint(targets[0].ImageID, desired)
	switch {
	case state == store.NapArmed:
		if slices.ContainsFunc(targets, func(s docker.ContainerState) bool { return !s.Running }) {
			return nil, "a replica is not running", nil
		}
		resolved, err := c.napResolved(ctx, desired)
		if err != nil {
			return nil, "env could not be resolved", nil
		}
		pausing := store.NapPausingPrefix + static + "/" + resolved
		if err := c.swapNap(ctx, state, pausing); err != nil {
			return nil, "", err
		}
		return c.pauseReplicas(ctx, rt, targets, pausing)
	case strings.HasPrefix(state, store.NapPausingPrefix):
		mark := strings.TrimPrefix(state, store.NapPausingPrefix)
		if !strings.HasPrefix(mark, static+"/") {
			return nil, "config or image changed", nil
		}
		if slices.ContainsFunc(targets, func(s docker.ContainerState) bool { return !s.Running && !s.Paused }) {
			return nil, "a replica exited", nil
		}
		return c.pauseReplicas(ctx, rt, targets, state)
	case strings.HasPrefix(state, store.NapNappedPrefix):
		if !strings.HasPrefix(strings.TrimPrefix(state, store.NapNappedPrefix), static+"/") {
			return nil, "config or image changed", nil
		}
		// Running or exited here means the host or Docker restarted under the nap.
		if slices.ContainsFunc(targets, func(s docker.ContainerState) bool { return !s.Paused }) {
			return nil, "a replica is no longer paused", nil
		}
		return napNames(targets), "", nil
	default:
		return nil, "unknown nap state", nil
	}
}

func (c *Controller) pauseReplicas(ctx context.Context, rt napRuntime, targets []docker.ContainerState, pausing string) ([]string, string, error) {
	defer c.invalidateSnapshot()
	var done []string
	for _, t := range targets {
		if t.Paused {
			continue
		}
		if err := rt.PauseContainer(ctx, t.ID); err != nil {
			for _, id := range done {
				if uerr := rt.UnpauseContainer(ctx, id); uerr != nil {
					slog.Warn("application: unpause after failed nap", slog.String("app", c.serviceName), slog.String("error", uerr.Error()))
				}
			}
			// Recorded as dropped so the next pass removes them, even after a crash.
			if serr := c.swapNap(ctx, pausing, store.NapDrop); serr != nil {
				return nil, "", serr
			}
			return nil, "", fmt.Errorf("pause %s: %w", t.Name, err)
		}
		done = append(done, t.ID)
	}
	if err := c.swapNap(ctx, pausing, store.NapNappedPrefix+strings.TrimPrefix(pausing, store.NapPausingPrefix)); err != nil {
		return nil, "", err
	}
	if c.napReclaim != nil {
		ids := make([]string, len(targets))
		for i, t := range targets {
			ids[i] = t.ID
		}
		c.napReclaim(ctx, c.serviceName, ids)
	}
	return napNames(targets), "", nil
}

func napNames(cs []docker.ContainerState) []string {
	out := make([]string, len(cs))
	for i, s := range cs {
		out[i] = s.Name
	}
	return out
}

// napBlocker names why an app must sleep deep. A paused container keeps its
// host ports, which would stop port wake from listening on them.
func (c *Controller) napBlocker(ctx context.Context, desired *store.DesiredService, sidecars int) (string, error) {
	streams, err := c.streamHostPorts(ctx, desired.Name)
	if err != nil {
		return "", err
	}
	switch {
	case c.replicaIndexes.set:
		return "spread across nodes", nil
	case len(desired.Sidecars) > 0 || desired.Egress != nil || sidecars > 0:
		return "has sidecars or an egress policy", nil
	case desired.RunsToCompletion():
		return "runs to completion", nil
	case (desired.HostPort != nil && *desired.HostPort != 0) || len(desired.PublishedPorts) > 0 || len(streams) > 0:
		return "holds fixed host ports", nil
	case desired.EnvDirty:
		return "env changes are waiting for a restart", nil
	}
	return "", nil
}

// napTargets returns the current release's replicas, or false if any is absent.
func (c *Controller) napTargets(desired *store.DesiredService, owned []docker.ContainerState) ([]docker.ContainerState, bool) {
	replicas := desired.Replicas
	if replicas <= 0 {
		replicas = store.DefaultReplicas
	}
	out := make([]docker.ContainerState, 0, replicas)
	for i := range replicas {
		name := replicaContainerName(c.serviceName, NameImage(*desired), desired.RestartNonce, i)
		at := slices.IndexFunc(owned, func(s docker.ContainerState) bool { return s.Name == name })
		if at < 0 {
			return nil, false
		}
		out = append(out, owned[at])
	}
	return out, true
}

func (c *Controller) napResolved(ctx context.Context, desired *store.DesiredService) (string, error) {
	env, err := c.resolveEnv(ctx, desired)
	if err != nil {
		return "", err
	}
	files, err := c.resolveFiles(ctx, desired, env)
	if err != nil {
		return "", err
	}
	return c.resolvedFingerprint(env, files), nil
}

// endNap thaws a woken service's paused replicas when they still match what is
// wanted, and removes the rest so the normal pass creates fresh ones. It only
// touches paused containers while a nap is recorded, never a backup's pause.
func (c *Controller) endNap(ctx context.Context, desired *store.DesiredService) error {
	state, err := c.napState(ctx)
	if err != nil || state == "" {
		return err
	}
	if state == store.NapArmed {
		return c.swapNap(ctx, state, "")
	}
	listed, err := c.listPrefix(ctx, c.serviceName)
	if err != nil {
		return fmt.Errorf("list containers for %s: %w", c.serviceName, err)
	}
	owned := c.filterStale(withNamePrefix(listed, c.serviceName+"-"), nil)
	mark, napped := strings.CutPrefix(state, store.NapNappedPrefix)
	if !napped {
		mark, napped = strings.CutPrefix(state, store.NapPausingPrefix)
	}
	var keep []string
	if targets, ok := c.napTargets(desired, owned); napped && ok && c.releasedErr == nil {
		resolved, err := c.napResolved(ctx, desired)
		if err != nil {
			if c.retryNapEnv(ctx, state) {
				return fmt.Errorf("resolve env to wake the nap: %w", err)
			}
			// Staying paused would never wake; replace and let the normal pass report it.
			c.logNap("env could not be resolved, replacing the containers", err.Error())
		}
		if err == nil && mark == staticFingerprint(targets[0].ImageID, desired)+"/"+resolved {
			keep = napNames(targets)
		}
	}
	rt, _ := c.runtime.(napRuntime)
	var remove []docker.ContainerState
	for _, s := range owned {
		switch {
		case s.Running:
		// Without the released settings nothing can replace them, so all wake as they are and none is removed.
		case s.Paused && rt != nil && (c.releasedErr != nil || slices.Contains(keep, s.Name)):
			if err := rt.UnpauseContainer(ctx, s.ID); err != nil {
				if c.releasedErr != nil {
					return fmt.Errorf("unpause %q: %w", s.Name, err)
				}
				c.logNap("unpause failed, replacing the container", err.Error())
				remove = append(remove, s)
			}
		case c.releasedErr != nil:
		default:
			remove = append(remove, s)
		}
	}
	defer c.invalidateSnapshot()
	if err := c.removeContainers(ctx, remove); err != nil {
		return err
	}
	napEnvFailures.Delete(napEnvKey{c.napStore, c.serviceName})
	return c.swapNap(ctx, state, "")
}

// pausedRequeue is how soon a pass looks again at an app a volume backup keeps paused.
const pausedRequeue = 5 * time.Second

// errPausedMidPass means a container was paused after the pass began. It is left
// alone: starting or replacing it would break the backup that paused it.
var errPausedMidPass = errors.New("container is paused")

func pausedNow(s docker.ContainerState) bool { return s.Paused || docker.PauseHeld(s.ID) }

func backupHeld(cs []docker.ContainerState) bool {
	return slices.ContainsFunc(cs, func(s docker.ContainerState) bool { return docker.PauseHeld(s.ID) })
}

// heldResult keeps the last status while a backup holds the app.
func heldResult() reconcile.Result { return reconcile.Result{RequeueAfter: pausedRequeue} }

// resumeOrphans unpauses containers no backup and no nap keeps paused, such as after
// a control plane restart during a backup. The caller has already ended any nap.
func (c *Controller) resumeOrphans(ctx context.Context, owned []docker.ContainerState) error {
	for _, s := range owned {
		if !s.Paused {
			continue
		}
		// The listing may predate an unpause, so look again before acting.
		now, err := c.runtime.InspectByName(ctx, s.Name)
		if err != nil {
			return fmt.Errorf("inspect paused %q: %w", s.Name, err)
		}
		if now == nil || now.ID != s.ID || !now.Paused {
			c.invalidateSnapshot()
			continue
		}
		if docker.PauseHeld(s.ID) {
			return errPausedMidPass
		}
		rt, ok := c.runtime.(napRuntime)
		if !ok {
			return fmt.Errorf("%q is paused and this node cannot unpause it", s.Name)
		}
		err = rt.UnpauseContainer(ctx, s.ID)
		c.invalidateSnapshot()
		if err != nil {
			// A backup may have unpaused it first, which makes a second unpause fail.
			if again, ierr := c.runtime.InspectByName(ctx, s.Name); ierr == nil && (again == nil || !again.Paused) {
				continue
			}
			return fmt.Errorf("unpause %q: %w", s.Name, err)
		}
		c.logNap("resumed a container left paused", s.Name)
	}
	return nil
}

// thawForStop unpauses a container about to be stopped, so it can exit cleanly.
// It looks again: the listing that named it may predate a pause or unpause.
func (c *Controller) thawForStop(ctx context.Context, s docker.ContainerState) {
	rt, ok := c.runtime.(napRuntime)
	if !ok {
		return
	}
	now, err := c.runtime.InspectByName(ctx, s.Name)
	if err == nil && (now == nil || now.ID != s.ID || !now.Paused) {
		return
	}
	if err := rt.UnpauseContainer(ctx, s.ID); err != nil {
		c.logNap("unpause before stop failed", err.Error())
	}
}
