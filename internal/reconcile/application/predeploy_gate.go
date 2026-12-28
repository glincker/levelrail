package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	reasonPreDeployFailed  = "PreDeployHookFailed"
	reasonPreDeployRunning = "PreDeployHookRunning"
)

// preDeployLabelKey marks a container that must show a finished pre-deploy command before it is used.
var preDeployLabelKey = appspec.ReservedLabelPrefix + "predeploy"

// errHookUnfinished marks a command that was cut off, so its effect is unknown.
var errHookUnfinished = errors.New("cut off before the command reported an exit code")

var errPreDeployInterrupted = errors.New("the pre-deploy command was cut off and may be half applied: check the data, " +
	"then retry it (levelrail-cli apps processes <app> --retry-release) or deploy a fix")

var errPreDeployUnknown = errors.New("no record shows that the pre-deploy command ran for this running container: check the data, " +
	"then run it in a new container (levelrail-cli apps processes <app> --retry-release) or deploy again")

// preDeployRunStore keeps one pre-deploy run per container. Stores without it label and gate nothing.
type preDeployRunStore interface {
	SavePreDeployContainerRun(ctx context.Context, run store.PreDeployContainerRun) error
	FinishPreDeployContainerRun(ctx context.Context, containerID, status string) error
	ForgetPreDeployContainerRun(ctx context.Context, containerID string) error
	GetPreDeployContainerRun(ctx context.Context, containerID string) (*store.PreDeployContainerRun, error)
	UnfinishedPreDeployRuns(ctx context.Context, service, releaseID string) ([]store.PreDeployContainerRun, error)
}

// preDeployLabel is the label value for container name, "" when it runs no pre-deploy command.
func (c *Controller) preDeployLabel(name string, desired *store.DesiredService) string {
	// ref: 0d51d2d6aeed
	if _, ok := c.store.(preDeployRunStore); !ok || desired.Hooks == nil || desired.Hooks.PreDeploy == "" {
		return ""
	}
	if index, ok := ReplicaIndex(c.serviceName, name); !ok || index != 0 {
		return ""
	}
	return commandHash(desired.Hooks.PreDeploy)
}

// mayRestore refuses to start a stopped release whose record shows an unfinished pre-deploy command.
// A lost record is no such proof, and the release served before.
func (c *Controller) mayRestore(ctx context.Context, cs *docker.ContainerState) error {
	runs, ok := c.store.(preDeployRunStore)
	if !ok || cs.Labels[preDeployLabelKey] == "" {
		return nil
	}
	run, err := runs.GetPreDeployContainerRun(ctx, cs.ID)
	if err != nil {
		return err
	}
	if run == nil || run.Settled() || run.Status == store.PreDeployUnknown {
		return nil
	}
	return errors.New("its pre-deploy command never finished")
}

// PreDeployPending reports that replica 0 still owes its pre-deploy command after this pass.
func (c *Controller) PreDeployPending() bool { return c.preDeployPending }

// releaseProven reports whether state runs exactly the release whose rollout fully succeeded.
func (c *Controller) releaseProven(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) bool {
	static := staticFingerprint(state.ImageID, desired)
	return static != "" && strings.HasPrefix(c.provenMark(ctx), static+"/")
}

// gatePreDeploy keeps every strategy from adopting or restarting a replica 0 whose pre-deploy command
// never finished. One that never ran it is removed so the pass creates it anew. One that was cut off
// blocks the release until a person retries, as does a running container without any record, which is
// never removed. nil lets the pass go on.
func (c *Controller) gatePreDeploy(ctx context.Context, targets []string, desired *store.DesiredService) (*reconcile.Result, error) {
	c.unprovenRemoved, c.unprovenReleased = false, nil
	runs, ok := c.store.(preDeployRunStore)
	if !ok {
		c.preDeployPending = false
		return nil, nil
	}
	target := ""
	for i, t := range targets {
		if c.replicaIndexes.original(i) == 0 {
			target = t
		}
	}
	if target == "" {
		return nil, nil
	}
	block := func(reason string, cause error) (*reconcile.Result, error) {
		r := notReady(reason, cause)
		return &r, fmt.Errorf("application/%s: pre-deploy hook: %w", c.serviceName, cause)
	}
	lookupFailed := func(err error) (*reconcile.Result, error) {
		r, rerr := c.lookupFailed(err)
		return &r, rerr
	}
	proven := func() (*reconcile.Result, error) {
		c.preDeployPending = false
		return nil, nil
	}
	hash := c.preDeployLabel(target, desired)
	state, err := c.inspectByName(ctx, target)
	if err != nil {
		return lookupFailed(fmt.Errorf("inspect %q: %w", target, err))
	}
	if state != nil {
		if pausedNow(*state) {
			return nil, nil
		}
		if state.Labels[preDeployLabelKey] == "" {
			return proven()
		}
		run, err := runs.GetPreDeployContainerRun(ctx, state.ID)
		if err != nil {
			return block(reasonProcessStore, err)
		}
		if run != nil && run.Settled() {
			return proven()
		}
		if run == nil || run.Status == store.PreDeployUnknown {
			// The record is gone, as after restoring an older database: the proven release needs none.
			if c.releaseProven(ctx, state, desired) {
				if err := c.savePreDeployRun(ctx, state, desired, store.PreDeploySkipped); err != nil {
					return block(reasonProcessStore, err)
				}
				return proven()
			}
			if state.Running && hash == "" {
				return proven()
			}
			if state.Running {
				if run == nil {
					if err := c.savePreDeployRun(ctx, state, desired, store.PreDeployUnknown); err != nil {
						return block(reasonProcessStore, err)
					}
				}
				return block(reasonPreDeployFailed, errPreDeployUnknown)
			}
		}
	}
	if hash != "" {
		unfinished, err := runs.UnfinishedPreDeployRuns(ctx, c.serviceName, NameImage(*desired))
		if err != nil {
			return block(reasonProcessStore, err)
		}
		for _, run := range unfinished {
			if run.CommandHash != hash {
				continue
			}
			if run.Status == store.PreDeployUnknown {
				return block(reasonPreDeployFailed, errPreDeployUnknown)
			}
			if run.Status == store.PreDeployStarted {
				live, err := c.containerRunning(ctx, run.ContainerID)
				if err != nil {
					return lookupFailed(err)
				}
				// A restart loses the output, not the command, so it gets its full time limit.
				if live && time.Since(run.StartedAt) < c.hookLimit(ctx) {
					return block(reasonPreDeployRunning, errors.New("the pre-deploy command may still be running from before a restart"))
				}
				if err := runs.FinishPreDeployContainerRun(ctx, run.ContainerID, store.PreDeployInterrupted); err != nil {
					return block(reasonProcessStore, err)
				}
				// The process that ran it died without evidence, so an older success would still show.
				c.recordHookRun(ctx, store.HookTypePreDeploy, desired.Hooks.PreDeploy, 0, errPreDeployInterrupted.Error(), errPreDeployInterrupted)
			}
			names := run.Released
			if state != nil {
				if c.releasedErr != nil {
					return block(reasonPreDeployFailed, errPreDeployInterrupted)
				}
				if taken := state.Labels[releasedLabelKey]; taken != "" {
					names = taken
				}
				if _, err := c.removeUnproven(ctx, state); err != nil {
					return block(reasonPreDeployFailed, errors.Join(errPreDeployInterrupted, err))
				}
			}
			return block(reasonPreDeployFailed, errors.Join(errPreDeployInterrupted, c.restoreNamed(ctx, desired, names)))
		}
	}
	if state == nil {
		return nil, nil
	}
	if c.releasedErr != nil {
		// It could not be created again, so it stays until the settings are readable.
		return block(ReasonReleasedSettingsUnreadable, c.releasedErr)
	}
	released, err := c.removeUnproven(ctx, state)
	if err != nil {
		return block(reasonPreDeployFailed, err)
	}
	c.unprovenRemoved, c.unprovenReleased = true, released
	return nil, nil
}

// removeUnproven removes state and returns the stopped releases it had taken over from.
func (c *Controller) removeUnproven(ctx context.Context, state *docker.ContainerState) ([]docker.ContainerState, error) {
	released := c.releasedFromLabel(ctx, state)
	if state.Running {
		_ = c.stopContainer(ctx, state.ID)
	}
	if err := c.removeContainer(ctx, state.ID); err != nil {
		return nil, fmt.Errorf("remove %q, its pre-deploy command never finished: %w", state.Name, err)
	}
	return released, nil
}

// restoreNamed starts the stopped releases in names again while their successor is blocked. A pass that
// died after removing the successor never did so. Another running release keeps the port and the data.
func (c *Controller) restoreNamed(ctx context.Context, desired *store.DesiredService, names string) error {
	// Starting an older one-shot would rerun finished work.
	if names == "" || desired.RunsToCompletion() {
		return nil
	}
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return fmt.Errorf("list previous releases of %s: %w", c.serviceName, err)
	}
	wanted := strings.Split(names, ",")
	now := time.Now()
	var stopped []docker.ContainerState
	for _, cs := range all {
		if !ownsContainer(c.serviceName, cs.Name) || !c.ownsInstance(cs) {
			continue
		}
		named := slices.Contains(wanted, cs.Name)
		if cs.Running && !named {
			return nil
		}
		if cs.Running || !named {
			continue
		}
		if wait, _ := c.restartBackoff.remaining(cs.Name, now); wait <= 0 {
			stopped = append(stopped, cs)
		}
	}
	for _, cs := range stopped {
		c.restartBackoff.recordRestart(cs.Name, now)
	}
	return c.restoreReleased(ctx, stopped)
}

func (c *Controller) containerRunning(ctx context.Context, id string) (bool, error) {
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return false, fmt.Errorf("list containers of %s: %w", c.serviceName, err)
	}
	for _, cs := range all {
		if cs.ID == id {
			return cs.Running, nil
		}
	}
	return false, nil
}

// savePreDeployRun records state's run in status. No-op for a container without the label.
func (c *Controller) savePreDeployRun(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService, status string) error {
	runs, ok := c.store.(preDeployRunStore)
	hash := c.preDeployLabel(state.Name, desired)
	if !ok || hash == "" {
		return nil
	}
	return runs.SavePreDeployContainerRun(ctx, store.PreDeployContainerRun{
		ContainerID: state.ID, ServiceName: c.serviceName, ReleaseID: NameImage(*desired),
		CommandHash: hash, Status: status, StartedAt: time.Now(),
		Released: state.Labels[releasedLabelKey],
	})
}

// finishPreDeployRun records how the command ended, even when the pass was canceled meanwhile.
func (c *Controller) finishPreDeployRun(ctx context.Context, containerID string, runErr error) error {
	runs, ok := c.store.(preDeployRunStore)
	if !ok {
		return nil
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	switch {
	case runErr == nil:
		return runs.FinishPreDeployContainerRun(fctx, containerID, store.PreDeploySucceeded)
	case errors.Is(runErr, errHookUnfinished):
		return runs.FinishPreDeployContainerRun(fctx, containerID, store.PreDeployInterrupted)
	}
	return runs.FinishPreDeployContainerRun(fctx, containerID, store.PreDeployPending)
}

// forgetPreDeployRun drops the record of a removed container.
func (c *Controller) forgetPreDeployRun(ctx context.Context, containerID string) {
	runs, ok := c.store.(preDeployRunStore)
	if !ok {
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := runs.ForgetPreDeployContainerRun(fctx, containerID); err != nil {
		slog.Warn("reconcile: pre-deploy record of a removed container not dropped", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

// A command killed by a signal exits with 128 plus its number, 1 to 64. Higher codes are the command's own.
const (
	firstSignalExit = 129
	lastSignalExit  = 192
)

// ownTimeLimit lets only limit end a deploy command, not the pass's limit or a settings save, until
// the returned func runs. Teardown and shutdown still end it.
func ownTimeLimit(ctx context.Context, limit time.Duration) func() {
	reconcile.ExtendRun(ctx, limit)
	return shieldSpreadCall(ctx)
}

// hookKilled reports a nonzero exit that came from outside the command, so its work may be half done.
func (c *Controller) hookKilled(ctx context.Context, containerID string, code int) bool {
	if code >= firstSignalExit && code <= lastSignalExit {
		return true
	}
	c.invalidateSnapshot()
	running, err := c.containerRunning(ctx, containerID)
	return err != nil || !running
}

// hookStartUnknown reports a failed start that may still have reached the container.
func hookStartUnknown(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		errors.Is(err, docker.ErrDaemonUnresponsive) || errors.Is(err, docker.ErrNodeSlow)
}

// hookCleanupContext outlives a canceled pass long enough to stop and remove the container.
func (c *Controller) hookCleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), max(c.stopGrace, defaultStopGrace)+finishTimeout)
}
