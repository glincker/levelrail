package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ServiceRuntime is the daemon surface service containers need. *docker.Client satisfies it;
// other servers go through Config.NodeServices.
type ServiceRuntime interface {
	Create(ctx context.Context, spec docker.ContainerSpec) (string, error)
	Start(ctx context.Context, id string) error
	RemoveWithVolumes(ctx context.Context, id string, force bool) error
	InspectByName(ctx context.Context, name string) (*docker.ContainerState, error)
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
	ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error)
	TailLogs(ctx context.Context, name string, lines int) (string, error)
	EnsureLabeledNetwork(ctx context.Context, name string, labels map[string]string) (string, error)
	ListNetworksByPrefix(ctx context.Context, prefix string) ([]docker.NetworkInfo, error)
	RemoveNetwork(ctx context.Context, name string) error
}

// ServiceSupport is an optional ServiceRuntime check for a server that may be too old to run services safely.
type ServiceSupport interface {
	ServicesSupported() error
}

const (
	defaultServiceHealthTimeout = 2 * time.Minute
	minServiceHealthPoll        = time.Second
	defaultServiceReapTimeout   = 30 * time.Second
	serviceLogTailLines         = 20
)

var (
	errServicesUntrusted = errors.New("services are not available to untrusted runs (pull request from a fork, or on.pull_request.secrets: none)")
	errServicesRemote    = errors.New("services cannot run on this job's server: this control plane has no service runtime for other servers")
	errServicesOff       = errors.New("services are not configured on this control plane")
)

// ServiceLimits bounds a job's service containers.
type ServiceLimits struct {
	MaxPerJob      int
	MemoryBytes    int64
	MaxMemoryBytes int64
	NanoCPUs       int64
	MaxNanoCPUs    int64
	PidsLimit      int64
}

// DefaultServiceLimits applies when no settings reader is wired.
var DefaultServiceLimits = ServiceLimits{MaxPerJob: 5, MemoryBytes: 1 << 30, MaxMemoryBytes: 4 << 30, NanoCPUs: 1e9, MaxNanoCPUs: 4e9, PidsLimit: 1024}

// Smallest limits a job may lower a service to; Docker refuses far smaller memory values.
const (
	minServiceMemoryBytes int64 = 64 << 20
	minServiceNanoCPUs    int64 = 1e8
)

func (e *Engine) serviceLimits(ctx context.Context) ServiceLimits {
	// ref: 0693426940af
	if f := e.cfg.ServiceLimits; f != nil {
		return f(ctx)
	}
	return DefaultServiceLimits
}

// boundService picks the job's own value over the default, never above the ceiling.
func boundService(want, def, floor, ceil int64) int64 {
	v := def
	if want > 0 {
		v = max(want, floor)
	}
	return min(v, ceil)
}

func (l ServiceLimits) resources(r *Resources) *docker.Resources {
	var mem, cpu int64
	if r != nil {
		mem, _ = parseMemory(r.Memory)
		cpu = int64(r.CPU * 1e9)
	}
	return &docker.Resources{
		MemoryBytes: boundService(mem, l.MemoryBytes, minServiceMemoryBytes, l.MaxMemoryBytes),
		NanoCPUs:    boundService(cpu, l.NanoCPUs, minServiceNanoCPUs, l.MaxNanoCPUs),
	}
}

// serviceDroppedCaps are never needed by a database or cache and matter on a shared network.
var serviceDroppedCaps = []string{"MKNOD", "NET_RAW"}

func (e *Engine) localNode(nodeID string) bool {
	return nodeID == "" || (e.cfg.IsLocalNode != nil && e.cfg.IsLocalNode(nodeID))
}

// refuseServices fails a job with services anywhere they cannot be run safely.
func (e *Engine) refuseServices(run store.PipelineRun, jd *Job, nodeID string) error {
	switch {
	case len(jd.Services) == 0:
		return nil
	case run.Isolation != "":
		return errServicesUntrusted
	}
	rt, err := e.serviceRuntime(nodeID)
	if err != nil {
		return err
	}
	if s, ok := rt.(ServiceSupport); ok {
		return s.ServicesSupported()
	}
	return nil
}

// serviceRuntime returns the daemon that holds the services of jobs on nodeID.
func (e *Engine) serviceRuntime(nodeID string) (ServiceRuntime, error) {
	switch {
	case !e.localNode(nodeID) && e.cfg.NodeServices == nil:
		return nil, errServicesRemote
	case !e.localNode(nodeID):
		return e.cfg.NodeServices(nodeID)
	case e.cfg.Services == nil:
		return nil, errServicesOff
	}
	return e.cfg.Services, nil
}

func (e *Engine) serviceNetwork(runID, jobID string) string {
	return e.jobPrefix(runID, jobID) + "-svcnet"
}

func (e *Engine) serviceContainerPrefix(runID, jobID string) string {
	return e.jobPrefix(runID, jobID) + "-svc-"
}

// Ownership labels: cleanup removes only objects carrying these with a matching run.
func (e *Engine) runLabel() string        { return e.cfg.NamePrefix + ".pipeline.run" }
func (e *Engine) serviceLabel() string    { return e.cfg.NamePrefix + ".pipeline.service" }
func (e *Engine) serviceJobLabel() string { return e.cfg.NamePrefix + ".pipeline.service-job" }

func (e *Engine) serviceLabels(runID, jobID string) map[string]string {
	labels := map[string]string{e.runLabel(): runID, e.serviceJobLabel(): jobID}
	if e.cfg.InstanceID != "" {
		labels[spec.InstanceLabelKey] = e.cfg.InstanceID
	}
	return labels
}

// startServices creates the job's network and starts each service, waiting for it before the next.
func (jr *jobRun) startServices(ctx context.Context) error {
	if len(jr.jd.Services) == 0 {
		return nil
	}
	e := jr.e
	if err := e.refuseServices(jr.run, jr.jd, jr.row.NodeID); err != nil {
		return err
	}
	rt, err := e.serviceRuntime(jr.row.NodeID)
	if err != nil {
		return err
	}
	limits := e.serviceLimits(ctx)
	if n := len(jr.jd.Services); n > limits.MaxPerJob {
		return fmt.Errorf("job declares %d services, more than the %d allowed by the pipelines.service_max_per_job setting", n, limits.MaxPerJob)
	}
	e.removeServices(ctx, jr.run.ID, jr.row.ID, jr.row.NodeID)
	network := e.serviceNetwork(jr.run.ID, jr.row.ID)
	if _, err := rt.EnsureLabeledNetwork(ctx, network, e.serviceLabels(jr.run.ID, jr.row.ID)); err != nil {
		return fmt.Errorf("create service network: %w", err)
	}
	for _, svc := range jr.jd.Services {
		if err := jr.startService(ctx, rt, network, svc, limits); err != nil {
			return fmt.Errorf("service %q: %w", svc.Name, err)
		}
	}
	return nil
}

func (jr *jobRun) serviceSpec(ctx context.Context, network string, svc Service, limits ServiceLimits) (docker.ContainerSpec, error) {
	e := jr.e
	sc, err := jr.stepScope(ctx, Step{Env: svc.Env})
	if err != nil {
		return docker.ContainerSpec{}, err
	}
	env := make(map[string]string, len(svc.Env))
	for k, v := range svc.Env {
		iv, err := Interpolate(v, sc)
		if err != nil {
			return docker.ContainerSpec{}, fmt.Errorf("env %s: %w", k, err)
		}
		env[k] = iv
	}
	labels := e.serviceLabels(jr.run.ID, jr.row.ID)
	labels[e.serviceLabel()] = svc.Name
	return docker.ContainerSpec{
		Name:    e.serviceContainerPrefix(jr.run.ID, jr.row.ID) + svc.Name,
		Image:   svc.Image,
		Env:     env,
		Command: svc.Command,
		Labels:  labels,
		Network: &docker.NetworkAttachment{Name: network, Alias: svc.Name},
		CapDrop: serviceDroppedCaps,

		Resources: limits.resources(jr.jd.Resources),
		PidsLimit: limits.PidsLimit,
	}, nil
}

func (jr *jobRun) startService(ctx context.Context, rt ServiceRuntime, network string, svc Service, limits ServiceLimits) error {
	cspec, err := jr.serviceSpec(ctx, network, svc, limits)
	if err != nil {
		return err
	}
	jr.logJob(fmt.Sprintf("starting service %s (%s)", svc.Name, svc.Image))
	id, err := rt.Create(ctx, cspec)
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := rt.Start(ctx, id); err != nil {
		rmCtx, cancel := docker.DetachedContext(ctx)
		defer cancel()
		_ = rt.RemoveWithVolumes(rmCtx, id, true)
		return fmt.Errorf("start: %w", err)
	}
	if err := jr.waitService(ctx, rt, id, cspec.Name, svc); err != nil {
		jr.logServiceTail(context.WithoutCancel(ctx), rt, cspec.Name, svc.Name)
		return err
	}
	jr.logJob(fmt.Sprintf("service %s is ready", svc.Name))
	return nil
}

func (jr *jobRun) serviceTimeout(ctx context.Context, svc Service) time.Duration {
	limit := defaultServiceHealthTimeout
	if f := jr.e.cfg.ServiceHealthTimeout; f != nil {
		if d := f(ctx); d > 0 {
			limit = d
		}
	}
	if h := svc.Health; h != nil && h.Timeout > 0 && time.Duration(h.Timeout) < limit {
		limit = time.Duration(h.Timeout)
	}
	return limit
}

// servicePoll is the time between health checks, never under the floor.
func servicePoll(svc Service) time.Duration {
	if h := svc.Health; h != nil {
		return max(time.Duration(h.Interval), minServiceHealthPoll)
	}
	return minServiceHealthPoll
}

// waitService polls until the service is ready, it exits, or the wait runs out.
func (jr *jobRun) waitService(ctx context.Context, rt ServiceRuntime, id, name string, svc Service) error {
	timeout := jr.serviceTimeout(ctx, svc)
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	poll := servicePoll(svc)
	last, running := "not checked yet", 0
	for {
		state, err := rt.InspectByName(wctx, name)
		switch {
		case err != nil:
			last = "inspect failed: " + err.Error()
		case state == nil || !state.Running:
			return errors.New("exited before becoming healthy")
		case svc.Health != nil:
			if err := checkService(wctx, rt, id, svc.Health.Command); err == nil {
				return nil
			} else if wctx.Err() == nil {
				last = err.Error()
			}
		default:
			running++
			// Two sightings, so a service that crashes on boot is not called ready.
			if state.Health == "healthy" || (state.Health == "" && running > 1) {
				return nil
			}
			last = "image health status: " + firstNonEmpty(state.Health, "running")
		}
		select {
		case <-wctx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("did not become healthy within %s (last check: %s)", timeout, last)
		case <-time.After(poll):
		}
	}
}

// checkService runs the health command once; the script goes over stdin so it never shows in argv.
func checkService(ctx context.Context, rt ServiceRuntime, id, command string) error {
	rc, err := rt.ExecWithInput(ctx, id, []string{"sh", "-s"}, strings.NewReader(command+"\n"))
	if err != nil {
		return fmt.Errorf("health command could not run: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = rc.Close() })
	defer func() {
		stop()
		_ = rc.Close()
	}()
	_, err = io.Copy(io.Discard, rc)
	var ee *docker.ExecExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("health command exited with code %d", ee.ExitCode)
	}
	return err
}

func (jr *jobRun) logServiceTail(ctx context.Context, rt ServiceRuntime, container, service string) {
	out, err := rt.TailLogs(ctx, container, serviceLogTailLines)
	if err != nil {
		jr.logJob(fmt.Sprintf("could not read the log of service %s: %s", service, err))
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line != "" {
			jr.logJob(service + " | " + line)
		}
	}
}

// removeServices removes a job's service containers and network. Best effort and idempotent.
func (e *Engine) removeServices(ctx context.Context, runID, jobID, nodeID string) {
	ctx, cancel := docker.DetachedContext(ctx)
	defer cancel()
	e.removeServiceContainers(ctx, runID, jobID, nodeID)
	e.removeServiceNetwork(ctx, runID, jobID, nodeID)
}

func (e *Engine) removeServiceContainers(ctx context.Context, runID, jobID, nodeID string) {
	rt, err := e.serviceRuntime(nodeID)
	if err != nil {
		// An unreachable server is cleaned by reapServices once it is back.
		return
	}
	found, err := rt.ListByPrefix(ctx, e.serviceContainerPrefix(runID, jobID))
	if err != nil {
		e.cfg.Logger.Warn("pipeline: list service containers failed", slog.String("job_id", jobID), slog.String("error", err.Error()))
		return
	}
	for _, c := range found {
		if c.Labels[e.runLabel()] != runID || c.Labels[e.serviceLabel()] == "" {
			continue
		}
		if err := rt.RemoveWithVolumes(ctx, c.ID, true); err != nil {
			e.cfg.Logger.Warn("pipeline: remove service container failed", slog.String("container", c.Name), slog.String("error", err.Error()))
		}
	}
}

// removeServiceNetwork must follow removal of every container on the network. Another server
// does not report network labels, so there the exact name built from both ids is the proof.
func (e *Engine) removeServiceNetwork(ctx context.Context, runID, jobID, nodeID string) {
	rt, err := e.serviceRuntime(nodeID)
	if err != nil {
		return
	}
	name := e.serviceNetwork(runID, jobID)
	found, err := rt.ListNetworksByPrefix(ctx, name)
	if err != nil {
		e.cfg.Logger.Warn("pipeline: list service networks failed", slog.String("job_id", jobID), slog.String("error", err.Error()))
		return
	}
	for _, n := range found {
		if n.Name != name {
			continue
		}
		if e.localNode(nodeID) && (n.Labels[e.runLabel()] != runID || n.Labels[e.serviceJobLabel()] != jobID) {
			continue
		}
		if err := rt.RemoveNetwork(ctx, n.Name); err != nil {
			e.cfg.Logger.Warn("pipeline: remove service network failed", slog.String("network", n.Name), slog.String("error", err.Error()))
		}
	}
}

// reapServices removes what finished or parked jobs left behind after a crash. A run this
// database does not know is removed only when this instance's label marks it as pruned.
func (e *Engine) reapServices(ctx context.Context) {
	if e.cfg.ServiceNodes != nil {
		for _, nodeID := range e.cfg.ServiceNodes(ctx) {
			if !e.localNode(nodeID) {
				e.startNodeReap(nodeID)
			}
		}
	}
	rt := e.cfg.Services
	if rt == nil {
		return
	}
	found, err := rt.ListNetworksByPrefix(ctx, e.cfg.NamePrefix+"-pl-")
	if err != nil {
		e.cfg.Logger.Warn("pipeline: list service networks failed", slog.String("error", err.Error()))
		return
	}
	for _, n := range found {
		runID, jobID := n.Labels[e.runLabel()], n.Labels[e.serviceJobLabel()]
		owned := e.cfg.InstanceID != "" && n.Labels[spec.InstanceLabelKey] == e.cfg.InstanceID
		if runID == "" || jobID == "" || !e.serviceLeftover(ctx, runID, jobID, owned) {
			continue
		}
		e.cfg.Logger.Info("pipeline: removing leftover services", slog.String("run_id", runID), slog.String("job_id", jobID))
		e.removeJobContainers(ctx, store.PipelineRun{ID: runID}, store.PipelineJob{ID: jobID})
	}
}

func (e *Engine) serviceReapTimeout(ctx context.Context) time.Duration {
	if f := e.cfg.ServiceReapTimeout; f != nil {
		if d := f(ctx); d > 0 {
			return d
		}
	}
	return defaultServiceReapTimeout
}

// startNodeReap sweeps one server in the background, so a hung server never holds up a tick.
// A server whose last sweep is still running is skipped.
func (e *Engine) startNodeReap(nodeID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reapingNodes[nodeID] {
		return
	}
	e.reapingNodes[nodeID] = true
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer func() {
			e.mu.Lock()
			delete(e.reapingNodes, nodeID)
			e.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(e.base, e.serviceReapTimeout(e.base))
		defer cancel()
		e.reapNodeServices(ctx, nodeID)
	}()
}

// claimReap keeps a job from being launched while its leftovers are removed. It fails for a live job.
func (e *Engine) claimReap(jobID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, live := e.active[jobID]; live || e.reapingJobs[jobID] {
		return false
	}
	e.reapingJobs[jobID] = true
	return true
}

func (e *Engine) releaseReap(jobID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.reapingJobs, jobID)
}

type serviceJob struct{ runID, jobID string }

// reapNodeServices is reapServices for another server, where a job may have ended while the
// server was unreachable. Containers prove ownership by label, bare networks by a known job.
func (e *Engine) reapNodeServices(ctx context.Context, nodeID string) {
	rt, err := e.serviceRuntime(nodeID)
	if err != nil || e.cfg.InstanceID == "" {
		return
	}
	warn := func(what string, err error) {
		e.cfg.Logger.Warn("pipeline: list service "+what+" failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
	}
	prefix := e.cfg.NamePrefix + "-pl-"
	containers, err := rt.ListByPrefix(ctx, prefix)
	if err != nil {
		warn("containers", err)
		return
	}
	owned := map[serviceJob]bool{}
	for _, c := range containers {
		j := serviceJob{c.Labels[e.runLabel()], c.Labels[e.serviceJobLabel()]}
		if j.runID == "" || j.jobID == "" || c.Labels[spec.InstanceLabelKey] != e.cfg.InstanceID ||
			c.Name != e.serviceContainerPrefix(j.runID, j.jobID)+c.Labels[e.serviceLabel()] {
			continue
		}
		owned[j] = true
	}
	networks, err := rt.ListNetworksByPrefix(ctx, prefix)
	if err != nil {
		warn("networks", err)
	}
	for _, n := range networks {
		if j, ok := e.jobOfServiceNetwork(ctx, n.Name, nodeID); ok {
			owned[j] = true
		}
	}
	for j := range owned {
		if ctx.Err() != nil {
			// Whatever is left waits for the next sweep.
			return
		}
		e.reapNodeJob(ctx, j, nodeID)
	}
}

func (e *Engine) reapNodeJob(ctx context.Context, j serviceJob, nodeID string) {
	// Claimed before the status check, so the job cannot start between the check and the removal.
	if !e.claimReap(j.jobID) {
		return
	}
	defer e.releaseReap(j.jobID)
	if !e.serviceLeftover(ctx, j.runID, j.jobID, true) {
		return
	}
	e.cfg.Logger.Info("pipeline: removing leftover services", slog.String("run_id", j.runID), slog.String("job_id", j.jobID), slog.String("node_id", nodeID))
	e.removeJobContainers(ctx, store.PipelineRun{ID: j.runID}, store.PipelineJob{ID: j.jobID, NodeID: nodeID})
}

// jobOfServiceNetwork finds the job a network on nodeID was made for. A name that matches no
// recorded job of that server stays unknown, so its network is kept.
func (e *Engine) jobOfServiceNetwork(ctx context.Context, name, nodeID string) (serviceJob, bool) {
	finder, ok := e.cfg.Store.(runPrefixFinder)
	short, isService := strings.CutSuffix(strings.TrimPrefix(name, e.cfg.NamePrefix+"-pl-"), "-svcnet")
	runShort, _, both := strings.Cut(short, "-")
	if !ok || !isService || !both || runShort == "" {
		return serviceJob{}, false
	}
	runID, err := finder.GetPipelineRunIDByPrefix(ctx, runShort)
	if err != nil {
		return serviceJob{}, false
	}
	jobs, err := e.cfg.Store.ListPipelineJobs(ctx, runID)
	if err != nil {
		return serviceJob{}, false
	}
	for _, j := range jobs {
		if j.NodeID == nodeID && e.serviceNetwork(runID, j.ID) == name {
			return serviceJob{runID, j.ID}, true
		}
	}
	return serviceJob{}, false
}

func (e *Engine) serviceLeftover(ctx context.Context, runID, jobID string, owned bool) bool {
	e.mu.Lock()
	_, live := e.active[jobID]
	e.mu.Unlock()
	if live {
		return false
	}
	run, err := e.cfg.Store.GetPipelineRun(ctx, runID)
	if errors.Is(err, store.ErrPipelineRunNotFound) {
		return owned
	}
	if err != nil {
		return false
	}
	if store.IsPipelineTerminal(run.Status) {
		return true
	}
	jobs, err := e.cfg.Store.ListPipelineJobs(ctx, runID)
	if err != nil {
		return false
	}
	for _, j := range jobs {
		if j.ID == jobID {
			return store.IsPipelineTerminal(j.Status) || j.Status == store.PipelineStatusWaitingApproval
		}
	}
	return false
}
