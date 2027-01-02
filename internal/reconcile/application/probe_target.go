package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

// WithProbeLimits sets redirect, exec-output and default-timing bounds for
// readiness and liveness probes. Defaults to probe's own defaults.
func WithProbeLimits(l probe.Limits) Option {
	return func(ctrl *Controller) { ctrl.probeLimits = l }
}

// prober builds the Prober every readiness/liveness check uses. opts is
// almost always empty; deployProber is the one caller that passes
// probe.WithOnAttempt, scoped to deploy-time readiness probing alone.
func (c *Controller) prober(opts ...probe.Option) *probe.Prober {
	return probe.New(c.httpClient, runtimeExecutor{runtime: c.runtime, outputCap: c.probeLimits.ExecOutputBytes}, c.probeLimits, opts...)
}

func readinessProbeFor(desired *store.DesiredService) *store.ServiceProbe {
	if desired.Health == nil {
		return nil
	}
	return runnableProbe(desired.Health.Readiness, desired.Port)
}

// deployReadinessProbeFor is readinessProbeFor plus an implicit TCP connect
// to the declared port, so a release that never listens cannot be cut over.
// Deploy-time only, and only with the deploy-safety gate wired: re-checking
// already-running replicas keeps the explicit probe.
func (c *Controller) deployReadinessProbeFor(desired *store.DesiredService) *store.ServiceProbe {
	if p := readinessProbeFor(desired); p != nil {
		return p
	}
	// With no readiness probe, the startup probe is the deploy's gate.
	if p := startupProbeFor(desired); p != nil {
		return p
	}
	if c.gateDefaults != nil && desired.Port > 0 {
		return &store.ServiceProbe{TCP: true}
	}
	return nil
}

func livenessProbeFor(desired *store.DesiredService) *store.ServiceProbe {
	if desired.Health == nil {
		return nil
	}
	return runnableProbe(desired.Health.Liveness, desired.Port)
}

// runnableProbe drops an HTTP probe on a service with no port: there is
// nothing to connect to, so it is treated as unconfigured, as it always was.
func runnableProbe(p *store.ServiceProbe, port int) *store.ServiceProbe {
	if p == nil || (p.NeedsPort() && port == 0) {
		return nil
	}
	return p
}

// probeTarget resolves what a probe dials: its own port when it has one, else
// port. A port probe on a remote node dials its mesh address: the control
// plane's loopback is the wrong host.
func (c *Controller) probeTarget(ctx context.Context, state *docker.ContainerState, p store.ServiceProbe, port int, nodeID string) (probe.Target, error) {
	if p.Port > 0 && p.NeedsPort() {
		port = p.Port
	}
	if !p.NeedsPort() {
		t := probe.Target{ContainerID: state.ID}
		// TCP fallback for shell-less images where exec cannot run. Port 0
		// (compose import) uses the first published tcp port.
		if addr, err := PrimaryAddr(state, port); nodeID == "" && err == nil {
			t.FallbackAddr = addr
		}
		return t, nil
	}
	target, _, err := portTarget(ctx, c.meshPaths, c.runtime, state, port, nodeID)
	return target, err
}

// PortProbeTarget resolves a port probe as the reconciler does, but fails
// instead of dialing this process's loopback for a container on another node.
func PortProbeTarget(ctx context.Context, paths meshpath.Resolver, rt docker.Runtime, state *docker.ContainerState, port int, nodeID string) (probe.Target, error) {
	target, onNode, err := portTarget(ctx, paths, rt, state, port, nodeID)
	if err != nil {
		return probe.Target{}, err
	}
	if !onNode {
		return probe.Target{}, fmt.Errorf("node %s has no mesh path and its agent cannot probe for the control plane, update the agent or join the node to the mesh", nodeID)
	}
	return target, nil
}

// portTarget reports onNode false when the target is only this process's
// loopback although the container runs on another node.
func portTarget(ctx context.Context, paths meshpath.Resolver, rt docker.Runtime, state *docker.ContainerState, port int, nodeID string) (target probe.Target, onNode bool, err error) {
	addr, err := PrimaryAddr(state, port)
	if err != nil {
		return probe.Target{}, false, err
	}
	if nodeID == "" {
		return probe.Target{Addr: addr}, true, nil
	}
	if paths == nil {
		target = noMeshTarget(rt, addr)
		return target, target.Remote != nil, nil
	}
	path, err := paths.Path(ctx, nodeID)
	if err != nil {
		return probe.Target{}, false, fmt.Errorf("resolve mesh path to node %s: %w", nodeID, err)
	}
	if path.Local {
		return probe.Target{Addr: addr}, true, nil
	}
	if path.NoMesh {
		target = noMeshTarget(rt, addr)
		return target, target.Remote != nil, nil
	}
	if !path.Usable {
		return probe.Target{}, false, fmt.Errorf("the control plane cannot reach node %s over the WireGuard mesh, so the readiness probe never ran (the app itself was not checked): %s", nodeID, path.Reason)
	}
	primary, _ := docker.PrimaryPort(state.Ports, port)
	bound := primary.HostIP
	if ip := net.ParseIP(bound); ip != nil && ip.IsLoopback() {
		return probe.Target{}, false, fmt.Errorf("port is published on loopback of node %s, waiting for the mesh bind", nodeID)
	}
	if bound != "" && bound != "0.0.0.0" && bound != path.Address {
		return probe.Target{Addr: net.JoinHostPort(bound, strconv.Itoa(primary.HostPort))}, true, nil
	}
	return probe.Target{Addr: net.JoinHostPort(path.Address, strconv.Itoa(primary.HostPort))}, true, nil
}

// hostProber is a runtime whose agent can probe from its own host.
type hostProber interface {
	probe.RemoteChecker
	ProbesOnHost() bool
}

// noMeshTarget has the node's agent probe its own loopback when it can, since
// the control plane has no route to the node. A runtime without that ability
// (a local node, an older agent) keeps the loopback of this process.
func noMeshTarget(rt docker.Runtime, addr string) probe.Target {
	if hp, ok := rt.(hostProber); ok && hp.ProbesOnHost() {
		return probe.Target{Addr: addr, Remote: hp}
	}
	return probe.Target{Addr: addr}
}

// runtimeExecutor adapts docker.Runtime's streaming Exec to probe.Executor.
type runtimeExecutor struct {
	runtime   docker.Runtime
	outputCap int
}

func (e runtimeExecutor) ExecProbe(ctx context.Context, containerID string, cmd []string) (int, string, error) {
	rc, err := e.runtime.Exec(ctx, containerID, cmd)
	if err != nil {
		return 0, "", err
	}
	limit := e.outputCap
	if limit <= 0 {
		limit = probe.DefaultExecOutputBytes
	}

	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		buf := &cappedBuffer{limit: limit + 1}
		_, readErr := io.Copy(buf, rc)
		done <- result{out: buf.String(), err: readErr}
	}()

	select {
	case <-ctx.Done():
		// Closing the stream unblocks the copy; Docker has no API to kill
		// an exec'd process, so a hung command keeps running in the container.
		_ = rc.Close()
		return 0, "", ctx.Err()
	case r := <-done:
		_ = rc.Close()
		var exitErr *docker.ExecExitError
		switch {
		case r.err == nil:
			return 0, r.out, nil
		case errors.As(r.err, &exitErr):
			out := r.out
			if exitErr.Stderr != "" {
				out = joinOutput(out, exitErr.Stderr)
			}
			return exitErr.ExitCode, out, nil
		default:
			return 0, r.out, r.err
		}
	}
}

func joinOutput(stdout, stderr string) string {
	if stdout == "" {
		return stderr
	}
	return stdout + "\n" + stderr
}
