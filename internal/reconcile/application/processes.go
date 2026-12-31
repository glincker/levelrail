package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbadvisor/migrationlint"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// processSep splits service from process in a worker container name; service
// names cannot contain "_", so it never collides with another service.
const processSep = "_p_"

const (
	reasonReleaseFailed  = "ReleaseCommandFailed"
	reasonReleaseRunning = "ReleaseCommandRunning"
	reasonProcessFailed  = "WorkerProcessNotRunning"
	reasonProcessStore   = "ProcessStateUnavailable"
)

type processStore interface {
	GetServiceProcesses(ctx context.Context, service string) (map[string]appspec.Process, error)
	GetReleaseRun(ctx context.Context, service, image string) (*store.ReleaseRun, error)
	ClaimReleaseRun(ctx context.Context, service, image, owner string) (bool, error)
	FinishReleaseRun(ctx context.Context, service, image, status, output string) error
	ImagePreviouslyServed(ctx context.Context, service, image, localID string) (bool, error)
	MarkReleaseSkipped(ctx context.Context, service, image string) error
}

// finishTimeout bounds recording a release outcome after the pass was canceled.
const finishTimeout = 15 * time.Second

// WithWorkerStableAfter sets how long new workers must stay up, without a
// restart, before the previous ones are retired.
func WithWorkerStableAfter(d func(ctx context.Context) time.Duration) Option {
	// ref: 52cf234c0807
	return func(c *Controller) { c.workerStableAfter = d }
}

// releaseContainerRunning reports a release command container still alive, which
// after a crash may be mid-migration and must be left alone.
func (c *Controller) releaseContainerRunning(ctx context.Context) (bool, error) {
	state, err := c.runtime.InspectByName(ctx, c.releaseContainerName())
	if err != nil {
		return false, fmt.Errorf("inspect release container: %w", err)
	}
	return state != nil && state.Running, nil
}

func (c *Controller) releaseContainerName() string {
	return c.serviceName + processSep + appspec.ProcessRelease
}

// releaseOwner tells a run still held by this process from one a restart cut off.
var releaseOwner = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()

func (c *Controller) loadProcesses(ctx context.Context) (processStore, map[string]appspec.Process, error) {
	ps, ok := c.store.(processStore)
	if !ok {
		return nil, nil, nil
	}
	p, err := ps.GetServiceProcesses(ctx, c.serviceName)
	return ps, p, err
}

// releaseGate returns nil once desired's image may roll out. Anything else
// blocks the pass, so the previous release keeps serving.
func (c *Controller) releaseGate(ctx context.Context, ps processStore, procs map[string]appspec.Process, desired *store.DesiredService) (*reconcile.Result, error) {
	release, ok := procs[appspec.ProcessRelease]
	if !ok {
		return nil, nil
	}
	image := NameImage(*desired)
	block := func(reason string, cause error) (*reconcile.Result, error) {
		r := notReady(reason, cause)
		return &r, fmt.Errorf("application/%s: release: %w", c.serviceName, cause)
	}
	run, err := ps.GetReleaseRun(ctx, c.serviceName, image)
	if err != nil {
		return block(reasonProcessStore, err)
	}
	if run == nil {
		served, err := ps.ImagePreviouslyServed(ctx, c.serviceName, desired.Image, desired.LocalImageID())
		if err != nil {
			return block(reasonProcessStore, err)
		}
		if served {
			// Rollback, or a release newly added to an old image: never run it there.
			if c.replicaIndexes.holdsPrimary() {
				if err := ps.MarkReleaseSkipped(ctx, c.serviceName, image); err != nil {
					return block(reasonProcessStore, err)
				}
			}
			return nil, nil
		}
		if c.releasedErr != nil {
			return block(ReasonReleasedSettingsUnreadable, c.releasedErr)
		}
		if !c.replicaIndexes.holdsPrimary() {
			return block(reasonReleaseRunning, errors.New("waiting for the primary node to run the release command"))
		}
		running, err := c.releaseContainerRunning(ctx)
		if err != nil {
			return block(reasonProcessStore, err)
		}
		if running {
			return block(reasonReleaseRunning, errors.New("an earlier release command container is still running"))
		}
		claimed, err := ps.ClaimReleaseRun(ctx, c.serviceName, image, releaseOwner)
		if err != nil {
			return block(reasonProcessStore, err)
		}
		if !claimed {
			return block(reasonReleaseRunning, errors.New("release command already claimed"))
		}
		notice := ""
		if c.preDeployCheck != nil {
			// Only never-served images reach this point, so a refusal fails the release.
			var checkErr error
			notice, checkErr = c.preDeployCheck(ctx, migrationlint.JoinArgv(release.Command))
			if checkErr != nil {
				return c.refuseRelease(ctx, ps, image, release, notice, checkErr, block)
			}
		}
		output, runErr := c.runRelease(ctx, desired, release)
		status := store.ReleaseSucceeded
		if runErr != nil {
			status = store.ReleaseFailed
			output = strings.TrimSpace(output + "\n" + runErr.Error())
		}
		// A canceled pass still records the outcome, so the run never stays claimed.
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
		defer cancel()
		if err := ps.FinishReleaseRun(fctx, c.serviceName, image, status, output); err != nil {
			return block(reasonProcessStore, err)
		}
		c.recordHookRun(fctx, store.HookTypePreDeploy, strings.Join(release.Command, " "), exitCodeOf(runErr), notice+output, runErr)
		if runErr != nil {
			return block(reasonReleaseFailed, runErr)
		}
		return nil, nil
	}
	switch run.Status {
	case store.ReleaseSucceeded, store.ReleaseSkipped:
		return nil, nil
	case store.ReleaseRunning:
		if run.Owner == releaseOwner {
			return block(reasonReleaseRunning, errors.New("release command is still running"))
		}
		running, err := c.releaseContainerRunning(ctx)
		if err != nil {
			return block(reasonProcessStore, err)
		}
		if running {
			return block(reasonReleaseRunning, errors.New("release command container is still running from before a restart"))
		}
		// A half-applied migration must not be rerun without a person asking.
		msg := "interrupted by a control plane restart, retry it once the data is checked"
		if err := ps.FinishReleaseRun(ctx, c.serviceName, image, store.ReleaseFailed, msg); err != nil {
			return block(reasonProcessStore, err)
		}
		return block(reasonReleaseFailed, errors.New(msg))
	default:
		return block(reasonReleaseFailed, errors.New("release command failed for this image, retry it or deploy a fix"))
	}
}

// refuseRelease records a release the pre-deploy check would not run as failed.
func (c *Controller) refuseRelease(ctx context.Context, ps processStore, image string, release appspec.Process, notice string, cause error,
	block func(string, error) (*reconcile.Result, error),
) (*reconcile.Result, error) {
	output := strings.TrimSpace(notice + "\n" + cause.Error())
	if err := ps.FinishReleaseRun(ctx, c.serviceName, image, store.ReleaseFailed, output); err != nil {
		return block(reasonProcessStore, err)
	}
	c.recordHookRun(ctx, store.HookTypePreDeploy, strings.Join(release.Command, " "), 0, output, cause)
	return block(reasonReleaseFailed, cause)
}

type releaseExitError struct{ code int }

func (e *releaseExitError) Error() string { return fmt.Sprintf("release command exited %d", e.code) }

func exitCodeOf(err error) int {
	var e *releaseExitError
	if errors.As(err, &e) {
		return e.code
	}
	return 0
}

// runRelease runs the release command once in a fresh container of the new image.
func (c *Controller) runRelease(ctx context.Context, desired *store.DesiredService, release appspec.Process) (string, error) {
	timeout := c.hookLimit(ctx)
	if d, err := time.ParseDuration(release.Timeout); err == nil && d > 0 {
		timeout = d
	}
	defer ownTimeLimit(ctx, timeout)()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	name := c.releaseContainerName()
	// Remove a stopped leftover so the name is free; a running one is never touched.
	old, err := c.runtime.InspectByName(runCtx, name)
	if err != nil {
		return "", fmt.Errorf("inspect old release container: %w", err)
	}
	if old != nil {
		if old.Running {
			return "", errors.New("release container is still running")
		}
		if err := c.removeContainer(runCtx, old.ID); err != nil {
			return "", fmt.Errorf("remove old release container: %w", err)
		}
	}
	built, err := c.BuildJobSpec(runCtx, desired, name, release.Command, nil)
	if err != nil {
		return "", fmt.Errorf("build release container: %w", err)
	}
	longest := 0
	for _, v := range built.SecretValues {
		longest = max(longest, len(v))
	}
	// Capture past the cap so redaction sees whole values before anything is cut.
	out, err := docker.RunToCompletionVia(runCtx, c.runtime, built.Spec, hookOutputCap+longest)
	output := redactTail(out.Output, built.SecretValues, longest, hookOutputCap)
	if err != nil {
		return output, errors.New(redactValues(err.Error(), built.SecretValues))
	}
	if out.ExitCode != 0 || out.OOMKilled {
		return output, &releaseExitError{code: out.ExitCode}
	}
	return output, nil
}

// redactTail redacts, then cuts to the last limit bytes. A runtime-truncated
// capture may start mid-secret, so longest bytes are dropped from its head.
func redactTail(raw string, secrets []string, longest, limit int) string {
	body, truncated := strings.CutPrefix(raw, docker.OutputTruncatedMarker)
	body = redactValues(body, secrets)
	if truncated {
		body = body[min(longest, len(body)):]
	}
	if len(body) > limit {
		body, truncated = body[len(body)-limit:], true
	}
	if truncated {
		return docker.OutputTruncatedMarker + strings.ToValidUTF8(body, "")
	}
	return body
}

func redactValues(s string, secrets []string) string {
	for _, v := range secrets {
		if v != "" {
			s = strings.ReplaceAll(s, v, "[redacted]")
		}
	}
	return s
}

// workerDesired is desired reshaped for one worker: same image, env, secrets
// and volumes, no ports, probes or hooks.
func workerDesired(desired *store.DesiredService, p appspec.Process) (*store.DesiredService, error) {
	w := *desired
	w.Command, w.Entrypoint = p.Command[1:], p.Command[:1]
	w.Port, w.HostPort, w.PublishedPorts, w.Domains = 0, nil, nil, nil
	w.Health, w.Hooks = nil, nil
	w.Runtime = workerRuntime(desired.Runtime)
	res, err := store.ProcessResources(desired.Resources, p)
	if err != nil {
		return nil, err
	}
	w.Resources = res
	return &w, nil
}

// reconcileWorkers converges every worker onto the release web is serving.
// A worker's old containers go only once all of its new ones stayed up long enough.
func (c *Controller) reconcileWorkers(ctx context.Context, procs map[string]appspec.Process, desired *store.DesiredService) error {
	if !c.replicaIndexes.holdsPrimary() {
		return nil
	}
	var minUp time.Duration
	if c.workerStableAfter != nil {
		minUp = c.workerStableAfter(ctx)
	}
	var keep []string
	var errs []error
	for _, proc := range appspec.WorkerNames(procs) {
		names, settled, err := c.reconcileWorker(ctx, proc, procs[proc], desired, minUp)
		keep = append(keep, names...)
		if err != nil || !settled {
			// Keep everything this worker has, old release included.
			all, lerr := c.listPrefix(ctx, c.serviceName+processSep+proc+"-")
			if lerr != nil {
				return errors.Join(err, lerr)
			}
			for _, cs := range all {
				keep = append(keep, cs.Name)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("process %s: %w", proc, err))
			}
		}
	}
	if err := c.removeWorkers(ctx, keep); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (c *Controller) reconcileWorker(ctx context.Context, proc string, p appspec.Process, desired *store.DesiredService, minUp time.Duration) ([]string, bool, error) {
	replicas := 1
	if p.Replicas != nil {
		replicas = *p.Replicas
	}
	if len(p.Command) == 0 {
		return nil, false, errors.New("command is empty")
	}
	w, err := workerDesired(desired, p)
	if err != nil {
		return nil, false, err
	}
	shape, err := json.Marshal(p.Command)
	if err != nil {
		return nil, false, err
	}
	res, err := json.Marshal(p.Resources)
	if err != nil {
		return nil, false, err
	}
	var names []string
	settled := true
	for i := range replicas {
		name := replicaContainerName(c.serviceName+processSep+proc, NameImage(*desired), desired.RestartNonce+string(shape)+string(res), i)
		names = append(names, name)
		state, err := c.runtime.InspectByName(ctx, name)
		if err != nil {
			return names, false, fmt.Errorf("inspect %q: %w", name, err)
		}
		switch {
		case state == nil:
			if err := c.createAndStart(ctx, name, w, nil); err != nil {
				return names, false, err
			}
		case !state.Running:
			if err := c.restartWorker(ctx, name, state.ID, w); err != nil {
				return names, false, fmt.Errorf("restart %q: %w", name, err)
			}
		default:
			c.sweepRestartPolicy(ctx, state, w)
			ok, err := c.workerSettled(ctx, state, minUp)
			if err != nil {
				return names, false, fmt.Errorf("inspect %q: %w", name, err)
			}
			settled = settled && ok
			continue
		}
		state, err = c.runtime.InspectByName(ctx, name)
		if err != nil {
			return names, false, fmt.Errorf("inspect %q: %w", name, err)
		}
		if state == nil || !state.Running {
			return names, false, fmt.Errorf("%q exited right after starting", name)
		}
		// Started this pass: it has proven nothing yet.
		settled = settled && minUp <= 0
	}
	return names, settled, nil
}

// restartWorker starts a stopped worker, or creates it again when its secret
// files did not survive (host reboot), since Start can then never succeed.
func (c *Controller) restartWorker(ctx context.Context, name, id string, w *store.DesiredService) error {
	err := c.startContainer(ctx, id)
	if !errors.Is(err, docker.ErrSecretFilesMissing) {
		return err
	}
	if c.releasedErr != nil {
		return fmt.Errorf("%w (not recreated: %w)", err, c.releasedErr)
	}
	if err := c.removeContainer(ctx, id); err != nil {
		return fmt.Errorf("remove to recreate: %w", err)
	}
	return c.createAndStart(ctx, name, w, nil)
}

// workerSettled reports a running worker up for minUp with no restarts. Unknown
// age counts as not settled.
func (c *Controller) workerSettled(ctx context.Context, state *docker.ContainerState, minUp time.Duration) (bool, error) {
	if minUp <= 0 {
		return true, nil
	}
	since := state.Created
	if inspector, ok := c.runtime.(docker.ExitStateInspector); ok {
		es, err := inspector.InspectExitState(ctx, state.Name)
		if err != nil {
			return false, err
		}
		if es != nil {
			if !es.Running || es.RestartCount > 0 {
				return false, nil
			}
			if !es.StartedAt.IsZero() {
				since = es.StartedAt
			}
		}
	}
	return !since.IsZero() && time.Since(since) >= minUp, nil
}

// removeWorkers removes this service's worker containers other than keep.
func (c *Controller) removeWorkers(ctx context.Context, keep []string) error {
	all, err := c.listPrefix(ctx, c.serviceName+processSep)
	if err != nil {
		return fmt.Errorf("list worker containers: %w", err)
	}
	return c.removeContainers(ctx, c.filterWorkers(all, keep))
}

// filterWorkers picks this service's removable worker containers out of all.
func (c *Controller) filterWorkers(all []docker.ContainerState, keep []string) []docker.ContainerState {
	kept := make(map[string]bool, len(keep))
	for _, n := range keep {
		kept[n] = true
	}
	var stale []docker.ContainerState
	for _, cs := range all {
		rest, ok := strings.CutPrefix(cs.Name, c.serviceName+processSep)
		if !ok || kept[cs.Name] || !c.ownsInstance(cs) || rest == "" {
			continue
		}
		if cs.Name == c.releaseContainerName() && cs.Running {
			continue
		}
		stale = append(stale, cs)
	}
	return stale
}

func withNamePrefix(all []docker.ContainerState, prefix string) []docker.ContainerState {
	var out []docker.ContainerState
	for _, cs := range all {
		if strings.HasPrefix(cs.Name, prefix) {
			out = append(out, cs)
		}
	}
	return out
}
