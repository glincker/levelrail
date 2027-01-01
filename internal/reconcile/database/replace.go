package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// parkedSuffix names the old container while its replacement is created.
const parkedSuffix = ".prev"

// ParkedContainerName is the name a container holds while it is being replaced.
func ParkedContainerName(container string) string { return container + parkedSuffix }

type containerRenamer interface {
	RenameContainer(ctx context.Context, id, name string) error
}

type exitTimesReporter interface{ ReportsExitTimes() bool }

// certSwap rewrites the TLS key for the replacement, and back for the old container.
type certSwap struct{ issue, undo func() error }

func (s certSwap) restore() error {
	// ref: c073857ee414
	if s.undo == nil {
		return nil
	}
	return s.undo()
}

// failedReplace is a replacement that did not start, kept until desired state changes.
type failedReplace struct {
	spec  docker.ContainerSpec
	cause error
}

// heldReplaceError means the old container still serves and the same spec is not tried again.
type heldReplaceError struct{ cause error }

func (e *heldReplaceError) Error() string {
	return fmt.Sprintf("the previous container still serves, and this change is not retried until the settings change: %v", e.cause)
}

// replaceContainer swaps old for a container built from spec, strictly in
// sequence so the data volume is never mounted by two containers at once.
// The old container is kept until the new one has started, and is brought
// back only when that is proven safe, see rollBack.
// certs is used once the replace is allowed, while the old container is still in place.
func (c *Controller) replaceContainer(ctx context.Context, old *docker.ContainerState, spec docker.ContainerSpec, certs certSwap) error {
	if err := c.requireVolume(ctx, dataVolumeName(c.dbName), spec); err != nil {
		return err
	}
	if old.Running {
		if cause := c.shared.heldReplace(c.dbName, spec); cause != nil {
			return &heldReplaceError{cause}
		}
	}
	if err := c.pullBeforeReplace(ctx, spec); err != nil {
		return err
	}
	if err := c.shared.guard(c.dbName).allow(c.clock()); err != nil {
		return err
	}
	if certs.issue != nil {
		if err := certs.issue(); err != nil {
			return err
		}
	}
	grace := defaultStopTimeout
	if spec.StopTimeoutSeconds != nil {
		grace = time.Duration(*spec.StopTimeoutSeconds) * time.Second
	}
	// Always: old was read before the pull, and may have been started since.
	if err := c.runtime.Stop(ctx, old.ID, grace); err != nil {
		return errors.Join(fmt.Errorf("stop %q before replace: %w", old.Name, err), certs.restore())
	}
	if renamer, ok := c.runtime.(containerRenamer); ok {
		return c.replaceParked(ctx, renamer, old, spec, certs)
	}
	return c.replaceRemoved(ctx, old, spec, certs)
}

func (c *Controller) replaceParked(ctx context.Context, renamer containerRenamer, old *docker.ContainerState, spec docker.ContainerSpec, certs certSwap) error {
	// A canceled pass must still settle the old container.
	undo := context.WithoutCancel(ctx)
	restore := func() error {
		if err := certs.restore(); err != nil {
			return err
		}
		if err := c.stillOurs(undo); err != nil {
			return err
		}
		if err := renamer.RenameContainer(undo, old.ID, spec.Name); err != nil {
			return err
		}
		if spec.RestartPolicy != "" {
			c.setRestartPolicy(undo, old.ID, spec.RestartPolicy)
		}
		if err := c.stillOurs(undo); err != nil {
			return err
		}
		return c.startFenced(undo, old.ID)
	}
	c.setRestartPolicy(ctx, old.ID, restartPolicyNo)
	err := c.removeParked(ctx)
	if err == nil {
		err = renamer.RenameContainer(ctx, old.ID, ParkedContainerName(spec.Name))
	}
	if err != nil {
		return c.rollBack(undo, fmt.Errorf("set aside %q before replace: %w", spec.Name, err), old, spec, restore)
	}
	if err := c.createAndStart(ctx, spec); err != nil {
		return c.rollBack(undo, err, old, spec, restore)
	}
	// The next pass sweeps a leftover.
	if err := c.runtime.Remove(undo, old.ID, true); err != nil {
		return fmt.Errorf("remove the previous %q: %w", spec.Name, err)
	}
	return nil
}

// replaceRemoved serves runtimes that cannot rename (remote agents): after a
// failed upgrade a container with the previous image is created again.
func (c *Controller) replaceRemoved(ctx context.Context, old *docker.ContainerState, spec docker.ContainerSpec, certs certSwap) error {
	if err := c.runtime.Remove(ctx, old.ID, true); err != nil {
		return errors.Join(fmt.Errorf("remove %q before replace: %w", old.Name, err), certs.restore())
	}
	err := c.createAndStart(ctx, spec)
	if err == nil || docker.SameImageRef(old.Image, spec.Image) {
		return err
	}
	undo := context.WithoutCancel(ctx)
	return c.rollBack(undo, err, old, spec, func() error {
		if err := certs.restore(); err != nil {
			return err
		}
		previous := spec
		previous.Image = old.Image
		// The key is back to the old owner, so a later upgrade must see that it needs a rewrite.
		previous.Labels = maps.Clone(spec.Labels)
		if label := old.Labels[tlsCertLabelKey]; label != "" {
			previous.Labels[tlsCertLabelKey] = label
		} else {
			delete(previous.Labels, tlsCertLabelKey)
		}
		return c.createAndStart(undo, previous)
	})
}

// rollBack runs restore after a failed replace, unless the database was stopped, moved or deleted
// meanwhile, or the new container may have written to the volume. An unreadable row starts nothing.
func (c *Controller) rollBack(ctx context.Context, cause error, old *docker.ContainerState, spec docker.ContainerSpec, restore func() error) error {
	if errors.Is(cause, errPlacedElsewhere) {
		return c.discard(ctx)
	}
	if err := c.stillOurs(ctx); errors.Is(err, errPlacedElsewhere) {
		return c.discard(ctx)
	} else if err != nil {
		return errors.Join(cause, fmt.Errorf("previous container kept stopped: %w", err))
	}
	failed, err := c.runtime.InspectByName(ctx, spec.Name)
	if err != nil {
		return errors.Join(cause, fmt.Errorf("previous container kept stopped: %w", err))
	}
	if failed != nil && failed.ID != old.ID {
		if c.mayHaveRun(ctx, failed) {
			return fmt.Errorf("previous container not restored, the new one may have changed the data: %w", cause)
		}
		if err := c.runtime.Remove(ctx, failed.ID, true); err != nil {
			return errors.Join(cause, fmt.Errorf("remove the failed container: %w", err))
		}
	}
	if err := restore(); errors.Is(err, errPlacedElsewhere) {
		return c.discard(ctx)
	} else if err != nil {
		return errors.Join(cause, fmt.Errorf("restore the previous container: %w", err))
	}
	if !errors.Is(cause, context.Canceled) {
		c.shared.holdReplace(c.dbName, spec, cause)
	}
	return fmt.Errorf("previous container restored: %w", cause)
}

// discard removes every container of a database that was stopped, moved or deleted.
func (c *Controller) discard(ctx context.Context) error {
	if err := c.removeContainers(ctx); err != nil {
		// Not wrapped: a superseded pass is silent, and this failure must be seen.
		return fmt.Errorf("remove the superseded container: %v", err) //nolint:errorlint // see above
	}
	return fmt.Errorf("previous container not restored: %w", errPlacedElsewhere)
}

// stillOurs is the strict form of checkHome: starting the old container needs a readable row.
func (c *Controller) stillOurs(ctx context.Context) error {
	now, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return errPlacedElsewhere
	}
	if err != nil || now == nil {
		return errors.Join(errors.New("read desired state"), err)
	}
	if now.Suspended || c.builtForOtherHome(now) {
		return errPlacedElsewhere
	}
	return nil
}

// mayHaveRun is false only when the runtime proves the container never started.
func (c *Controller) mayHaveRun(ctx context.Context, state *docker.ContainerState) bool {
	inspector, ok := c.runtime.(docker.ExitStateInspector)
	if state.Running || !ok {
		return true
	}
	if r, ok := c.runtime.(exitTimesReporter); c.remoteNode && (!ok || !r.ReportsExitTimes()) {
		return true
	}
	es, err := inspector.InspectExitState(ctx, state.Name)
	if err != nil || es == nil {
		return true
	}
	return es.Running || es.Restarting || !es.StartedAt.IsZero()
}

// recoverParked settles a container that a crashed pass left parked, and returns what now holds
// the target name. The parked one comes back only if its replacement never started.
func (c *Controller) recoverParked(ctx context.Context, state *docker.ContainerState, engine string, material *TLSMaterial) (*docker.ContainerState, error) {
	renamer, ok := c.runtime.(containerRenamer)
	if !ok {
		return state, nil
	}
	target := containerName(c.dbName)
	parked, err := c.runtime.InspectByName(ctx, ParkedContainerName(target))
	if err != nil || parked == nil {
		return state, err
	}
	if state != nil && state.Running {
		if err := c.stopAndRemove(ctx, parked); err != nil {
			slog.Warn("database: previous container not removed", slog.String("container", parked.Name), slog.String("error", err.Error()))
		}
		return state, nil
	}
	if parked.Running {
		if err := c.runtime.Stop(ctx, parked.ID, defaultStopTimeout); err != nil {
			return state, fmt.Errorf("stop %q: %w", parked.Name, err)
		}
	}
	if c.fence != nil && (parked.LabelsUnknown || containerEpoch(parked.Labels) != c.fence.Epoch) {
		return state, nil
	}
	if state != nil {
		if c.mayHaveRun(ctx, state) {
			return state, nil
		}
		if err := c.runtime.Remove(ctx, state.ID, true); err != nil {
			return state, fmt.Errorf("remove %q: %w", state.Name, err)
		}
	}
	// The crashed pass may have rewritten the key for the new image.
	if material != nil && parked.Labels[tlsCertLabelKey] != "" {
		if err := c.writeCerts(ctx, c.dbName, certOwnerOf(engine, parked), material); err != nil {
			return nil, err
		}
	}
	if err := renamer.RenameContainer(ctx, parked.ID, target); err != nil {
		return nil, fmt.Errorf("restore %q: %w", parked.Name, err)
	}
	return c.runtime.InspectByName(ctx, target)
}

// certOwnerOf is the user the image of an existing container reads the key as.
func certOwnerOf(engine string, old *docker.ContainerState) int {
	switch {
	case engine == store.EngineClickHouse:
		return clickhouseUID
	case engine != store.EnginePostgres:
		return dbTLSUID
	}
	label := old.Labels[tlsCertLabelKey]
	if strings.HasSuffix(label, "-uid70") || (label == "" && (strings.Contains(old.Image, "alpine") || strings.Contains(old.Image, "timescale"))) {
		return postgresAlpineUID
	}
	return dbTLSUID
}

// setRestartPolicy is best effort: Docker does not restart a container that was stopped on request.
func (c *Controller) setRestartPolicy(ctx context.Context, id, policy string) {
	syncer, ok := c.runtime.(docker.RestartPolicySyncer)
	if !ok {
		return
	}
	if _, err := syncer.SyncRestartPolicy(ctx, id, policy); err != nil {
		slog.Warn("database: restart policy not changed for replace", slog.String("database", c.dbName), slog.String("policy", policy), slog.String("error", err.Error()))
	}
}

func (c *Controller) stopAndRemove(ctx context.Context, state *docker.ContainerState) error {
	if state.Running {
		if err := c.runtime.Stop(ctx, state.ID, defaultStopTimeout); err != nil {
			return fmt.Errorf("stop %q: %w", state.Name, err)
		}
	}
	if err := c.runtime.Remove(ctx, state.ID, true); err != nil {
		return fmt.Errorf("remove %q: %w", state.Name, err)
	}
	return nil
}

func (c *Controller) removeByName(ctx context.Context, name string) error {
	state, err := c.runtime.InspectByName(ctx, name)
	if err != nil {
		return fmt.Errorf("inspect %q: %w", name, err)
	}
	if state == nil {
		return nil
	}
	return c.stopAndRemove(ctx, state)
}

func (c *Controller) removeParked(ctx context.Context) error {
	return c.removeByName(ctx, ParkedContainerName(containerName(c.dbName)))
}

// removeContainers removes the container under both names. The parked name is
// checked twice, since a running replace can rename between two looks.
func (c *Controller) removeContainers(ctx context.Context) error {
	target := containerName(c.dbName)
	for _, name := range []string{ParkedContainerName(target), target, ParkedContainerName(target)} {
		if err := c.removeByName(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

func (s *SharedState) holdReplace(name string, spec docker.ContainerSpec, cause error) {
	spec.OnPull = nil
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed[name] = failedReplace{spec: spec, cause: cause}
}

// heldReplace returns why spec failed the last time, nil if it may be tried.
func (s *SharedState) heldReplace(name string, spec docker.ContainerSpec) error {
	spec.OnPull = nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.failed[name]; ok && reflect.DeepEqual(f.spec, spec) {
		return f.cause
	}
	return nil
}

func (s *SharedState) clearReplace(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failed, name)
}
