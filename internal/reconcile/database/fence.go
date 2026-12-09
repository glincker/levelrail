package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// FenceStore is optional on Store: without it a database cannot have copies.
type FenceStore interface {
	GetDatabaseFence(ctx context.Context, name string) (*store.DatabaseFence, error)
}

// StartStore is what any code outside the controller needs to start a database container.
type StartStore interface {
	FenceStore
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	LockDatabaseFence(name string) func()
}

// Losing this on *store.DB would silently turn the fence off.
var _ StartStore = (*store.DB)(nil)

const (
	fenceEpochLabelKey = "levelrail.fence-epoch"
	restartPolicyNo    = "no"

	reasonFenceUnknown    = "FenceUnknown"
	reasonFencedStale     = "FencedStaleWriter"
	reasonFencedNotWriter = "FencedNotPrimary"
	reasonFencedNoSupport = "FencedAgentUnsupported"
)

var errFenced = errors.New("the writer fence does not allow starting this database")

// containerEpoch reads a container's epoch. One built before the database had
// copies carries no label and belongs to the first epoch; garbage matches none.
func containerEpoch(labels map[string]string) uint64 {
	// ref: b70b99a625fd
	raw, ok := labels[fenceEpochLabelKey]
	if !ok {
		return 1
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// writerAllowed reports whether the record names nodeID as the current writer.
func writerAllowed(f *store.DatabaseFence, nodeID string) bool {
	return f.Epoch > 0 && f.HasPrimary && f.PrimaryNodeID == nodeID && f.PrimaryEpoch == f.Epoch
}

// fenceGate loads the fence for this pass and ends it when the container may not run.
// Only a container that may not be the writer is touched, and only to stop it.
func (c *Controller) fenceGate(ctx context.Context, desired *store.DesiredDatabase, state *docker.ContainerState) (reconcile.Result, bool, error) {
	c.fence = nil
	fs, ok := c.store.(FenceStore)
	if !ok || !desired.HasWriterFence {
		return reconcile.Result{}, false, nil
	}
	f, err := fs.GetDatabaseFence(ctx, c.dbName)
	if err == nil && f == nil {
		err = fmt.Errorf("%w: the database has copies but no fence record", errFenced)
	}
	if err != nil {
		return notReady(reasonFenceUnknown, err), true, fmt.Errorf("database/%s: %w", c.dbName, err)
	}
	c.fence = f
	if !writerAllowed(f, desired.NodeID) {
		return c.refuseAndStop(ctx, desired, state, reasonFencedNotWriter,
			fmt.Errorf("%w: this node is not recorded as the writer for epoch %d", errFenced, f.Epoch))
	}
	// Before the agent support check: stopping a stale writer needs no fence support.
	if state != nil && !state.LabelsUnknown {
		if have := containerEpoch(state.Labels); have != f.Epoch {
			return c.refuseAndStop(ctx, desired, state, reasonFencedStale,
				fmt.Errorf("%w: container epoch %d, current epoch %d", errFenced, have, f.Epoch))
		}
	}
	// Checked before any mutation: replacing a container that cannot be started again is an outage.
	if !docker.CanFenceStart(c.runtime) || (state != nil && c.agentOutdated(ctx, desired.NodeID)) {
		return notReady(reasonFencedNoSupport, fmt.Errorf("%w: upgrade the agent on this node", errFenced)), true, nil
	}
	if state == nil {
		return reconcile.Result{}, false, nil
	}
	if state.LabelsUnknown {
		return notReady(reasonFenceUnknown, fmt.Errorf("%w: the node does not report which epoch the container belongs to", errFenced)), true, nil
	}
	// An old restart policy must be gone before this pass starts the container.
	if _, ok := c.runtime.(docker.RestartPolicySyncer); ok {
		if err := c.syncRestartPolicy(ctx, state, desired.NodeID); err != nil {
			return notReady(reasonFenceUnknown, err), true, fmt.Errorf("database/%s: %w", c.dbName, err)
		}
	}
	return reconcile.Result{}, false, nil
}

// refuseAndStop leaves no second writer running. A policy that cannot be cleared
// fails the pass, after the stop so the failure never keeps the writer alive.
func (c *Controller) refuseAndStop(ctx context.Context, desired *store.DesiredDatabase, state *docker.ContainerState, reason string, cause error) (reconcile.Result, bool, error) {
	policyErr := c.syncRestartPolicy(ctx, state, desired.NodeID)
	if state != nil && state.Running {
		if err := c.runtime.Stop(ctx, state.ID, defaultStopTimeout); err != nil {
			return notReady(reason, err), true, fmt.Errorf("database/%s: stop fenced container: %w", c.dbName, err)
		}
	}
	if policyErr != nil {
		return notReady(reason, policyErr), true, fmt.Errorf("database/%s: %w", c.dbName, policyErr)
	}
	return notReady(reason, cause), true, nil
}

// needsFencedRecreate covers a node that cannot change a restart policy in
// place: only a new container loses the old policy and gains the epoch label.
func (c *Controller) needsFencedRecreate(state *docker.ContainerState, labelsKnown bool) bool {
	if c.fence == nil || !labelsKnown {
		return false
	}
	if _, ok := c.runtime.(docker.RestartPolicySyncer); ok {
		return false
	}
	_, labeled := state.Labels[fenceEpochLabelKey]
	return !labeled
}

// lockWriterStart holds dbName's fence and returns it, nil for a database without
// copies. The caller starts and then calls unlock; on error nothing is held.
func lockWriterStart(ctx context.Context, st FenceStore, desiredOf func(context.Context, string) (*store.DesiredDatabase, error), dbName string) (*store.DatabaseFence, func(), error) {
	unlock := func() {}
	if l, ok := st.(interface{ LockDatabaseFence(string) func() }); ok {
		unlock = l.LockDatabaseFence(dbName)
	}
	f, err := st.GetDatabaseFence(ctx, dbName)
	if err == nil && f == nil {
		return nil, unlock, nil
	}
	desired, derr := desiredOf(ctx, dbName)
	switch {
	case derr != nil:
		err = errors.Join(err, derr)
	// A database that never had copies does not depend on reading the fence.
	case err != nil && !desired.HasWriterFence:
		return nil, unlock, nil
	case err == nil && !writerAllowed(f, desired.NodeID):
		err = errors.New("this node is not recorded as the writer")
	}
	if err != nil {
		unlock()
		return nil, nil, fmt.Errorf("%w: %w", errFenced, err)
	}
	return f, unlock, nil
}

// startContext carries the epoch to an agent, which remembers the highest one it saw.
func startContext(ctx context.Context, dbName string, f *store.DatabaseFence) context.Context {
	if f == nil {
		return ctx
	}
	return docker.WithStartFence(ctx, "database:"+dbName+":"+f.Incarnation, f.Epoch)
}

// LockContainerStart is for code outside the controller that restarts a database
// container. Call it before stopping, start with the returned context, then unlock.
func LockContainerStart(ctx context.Context, st StartStore, rt docker.Runtime, container string) (context.Context, func(), error) {
	dbName, isDB := strings.CutPrefix(container, containerName(""))
	if st == nil || !isDB {
		return ctx, func() {}, nil
	}
	f, unlock, err := lockWriterStart(ctx, st, st.GetDesiredDatabase, dbName)
	if err != nil {
		return nil, nil, err
	}
	if f != nil {
		state, err := rt.InspectByName(ctx, container)
		switch {
		case err != nil:
			err = fmt.Errorf("%w: %w", errFenced, err)
		case state == nil || state.LabelsUnknown || containerEpoch(state.Labels) != f.Epoch:
			err = fmt.Errorf("%w: the container is not from the current epoch", errFenced)
		case !docker.CanFenceStart(rt):
			err = fmt.Errorf("%w: upgrade the agent on this node", errFenced)
		}
		if err != nil {
			unlock()
			return nil, nil, err
		}
	}
	return startContext(ctx, dbName, f), unlock, nil
}

// startFenced is the only way this controller starts a database container. It
// reads the fence again under its lock, so an epoch bumped during the pass wins.
func (c *Controller) startFenced(ctx context.Context, id string) error {
	fs, ok := c.store.(FenceStore)
	if !ok {
		return c.runtime.Start(ctx, id)
	}
	f, unlock, err := lockWriterStart(ctx, fs, c.store.GetDesiredDatabase, c.dbName)
	if err != nil {
		return err
	}
	defer unlock()
	if f == nil {
		if c.fence != nil {
			slog.Info("reconcile: database no longer has copies", slog.String("database", c.dbName))
		}
		return c.runtime.Start(ctx, id)
	}
	if c.fence == nil || f.Epoch != c.fence.Epoch {
		return fmt.Errorf("%w: the fence changed during this pass", errFenced)
	}
	return c.runtime.Start(startContext(ctx, c.dbName, f), id)
}
