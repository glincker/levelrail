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
		if !c.replicaIndexes.holdsPrimary() {
			return block(reasonReleaseRunning, errors.New("waiting for the primary node to run the release command"))
		}
		claimed, err := ps.ClaimReleaseRun(ctx, c.serviceName, image, releaseOwner)
		if err != nil {
			return block(reasonProcessStore, err)
		}
		if !claimed {
			return block(reasonReleaseRunning, errors.New("release command already claimed"))
		}
		output, runErr := c.runRelease(ctx, desired, release)
		if runErr != nil && ctx.Err() != nil {
			// Shutdown mid-run: the row stays running and the next boot fails it.
			return block(reasonReleaseRunning, runErr)
		}
		status := store.ReleaseSucceeded
		if runErr != nil {
			status = store.ReleaseFailed
			output = strings.TrimSpace(output + "\n" + runErr.Error())
		}
		if err := ps.FinishReleaseRun(ctx, c.serviceName, image, status, output); err != nil {
			return block(reasonProcessStore, err)
		}
		c.recordHookRun(ctx, store.HookTypePreDeploy, strings.Join(release.Command, " "), exitCodeOf(runErr), output, runErr)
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
	timeout := c.hookTimeout
	if d, err := time.ParseDuration(release.Timeout); err == nil && d > 0 {
		timeout = d
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	name := c.serviceName + processSep + appspec.ProcessRelease
	// Remove a leftover from an interrupted run so the name is free.
	if old, err := c.runtime.InspectByName(runCtx, name); err == nil && old != nil {
		if err := c.removeContainer(runCtx, old.ID); err != nil {
			return "", fmt.Errorf("remove old release container: %w", err)
		}
	}
	built, err := c.BuildJobSpec(runCtx, desired, name, release.Command, nil)
	if err != nil {
		return "", fmt.Errorf("build release container: %w", err)
	}
	out, err := docker.RunToCompletionVia(runCtx, c.runtime, built.Spec, hookOutputCap)
	output := redactValues(out.Output, built.SecretValues)
	if err != nil {
		return output, errors.New(redactValues(err.Error(), built.SecretValues))
	}
	if out.ExitCode != 0 || out.OOMKilled {
		return output, &releaseExitError{code: out.ExitCode}
	}
	return output, nil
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
	if p.Resources != nil {
		res := store.ServiceResources{}
		if desired.Resources != nil {
			res = *desired.Resources
		}
		if p.Resources.Memory != "" {
			n, err := appspec.ParseByteSize(strings.TrimSuffix(p.Resources.Memory, "i"), 1<<50)
			if err != nil {
				return nil, fmt.Errorf("memory: %w", err)
			}
			res.MemoryBytes = n
		}
		if p.Resources.CPU > 0 {
			res.NanoCPUs = int64(p.Resources.CPU * 1e9)
		}
		w.Resources = &res
	}
	return &w, nil
}

// reconcileWorkers converges every worker onto the release web is serving.
// A worker's old containers go only once all of its new ones are running.
func (c *Controller) reconcileWorkers(ctx context.Context, procs map[string]appspec.Process, desired *store.DesiredService) error {
	if !c.replicaIndexes.holdsPrimary() {
		return nil
	}
	var keep []string
	var errs []error
	for _, proc := range appspec.WorkerNames(procs) {
		names, err := c.reconcileWorker(ctx, proc, procs[proc], desired)
		keep = append(keep, names...)
		if err != nil {
			// Keep everything this worker has, old release included.
			all, lerr := c.listPrefix(ctx, c.serviceName+processSep+proc+"-")
			if lerr != nil {
				return errors.Join(err, lerr)
			}
			for _, cs := range all {
				keep = append(keep, cs.Name)
			}
			errs = append(errs, fmt.Errorf("process %s: %w", proc, err))
		}
	}
	if err := c.removeWorkers(ctx, keep); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (c *Controller) reconcileWorker(ctx context.Context, proc string, p appspec.Process, desired *store.DesiredService) ([]string, error) {
	replicas := 1
	if p.Replicas != nil {
		replicas = *p.Replicas
	}
	if len(p.Command) == 0 {
		return nil, errors.New("command is empty")
	}
	w, err := workerDesired(desired, p)
	if err != nil {
		return nil, err
	}
	shape, err := json.Marshal(p.Command)
	if err != nil {
		return nil, err
	}
	res, err := json.Marshal(p.Resources)
	if err != nil {
		return nil, err
	}
	var names []string
	for i := range replicas {
		name := replicaContainerName(c.serviceName+processSep+proc, NameImage(*desired), desired.RestartNonce+string(shape)+string(res), i)
		names = append(names, name)
		state, err := c.runtime.InspectByName(ctx, name)
		if err != nil {
			return names, fmt.Errorf("inspect %q: %w", name, err)
		}
		switch {
		case state == nil:
			if err := c.createAndStart(ctx, name, w, nil); err != nil {
				return names, err
			}
		case !state.Running:
			if err := c.startContainer(ctx, state.ID); err != nil {
				return names, fmt.Errorf("restart %q: %w", name, err)
			}
		default:
			c.sweepRestartPolicy(ctx, state, w)
			continue
		}
		state, err = c.runtime.InspectByName(ctx, name)
		if err != nil {
			return names, fmt.Errorf("inspect %q: %w", name, err)
		}
		if state == nil || !state.Running {
			return names, fmt.Errorf("%q exited right after starting", name)
		}
	}
	return names, nil
}

// removeWorkers removes this service's worker containers other than keep.
func (c *Controller) removeWorkers(ctx context.Context, keep []string) error {
	all, err := c.listPrefix(ctx, c.serviceName+processSep)
	if err != nil {
		return fmt.Errorf("list worker containers: %w", err)
	}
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
		stale = append(stale, cs)
	}
	return c.removeContainers(ctx, stale)
}
