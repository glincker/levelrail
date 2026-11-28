package agent

// Build driver selection on the node: which drivers this agent can run, and routing a dispatched build to one.

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/build"
)

// DriverRunners is a BuildRunner that routes each dispatched build to the runner of its driver.
type DriverRunners struct {
	byName map[string]BuildRunner
}

// NewDriverRunners keys runners by driver name, lower-cased; a build with no driver goes to buildkit.
func NewDriverRunners(runners map[string]BuildRunner) *DriverRunners {
	m := make(map[string]BuildRunner, len(runners))
	for name, r := range runners {
		if r != nil {
			m[strings.ToLower(name)] = r
		}
	}
	return &DriverRunners{byName: m}
}

// BuildDrivers lists the driver names this node can run, sorted.
func (d *DriverRunners) BuildDrivers() []string {
	out := make([]string, 0, len(d.byName))
	for name := range d.byName {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// SolveRemote runs req on the runner its driver names.
func (d *DriverRunners) SolveRemote(ctx context.Context, req build.RemoteRequest, out io.Writer, progress func(build.ProgressEvent)) (*build.Result, error) {
	name := driverName(req.Driver)
	r, ok := d.byName[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrAgentLacksBuildDriver, name)
	}
	return r.SolveRemote(ctx, req, out, progress)
}

func driverName(driver string) string {
	if driver == "" {
		return build.DriverBuildKit
	}
	return strings.ToLower(driver)
}

type driverLister interface{ BuildDrivers() []string }

// advertisedDrivers names what a session's runner can run: its own list, else buildkit for a plain runner.
func advertisedDrivers(runner BuildRunner) []string {
	if runner == nil {
		return nil
	}
	if l, ok := runner.(driverLister); ok {
		return l.BuildDrivers()
	}
	return []string{build.DriverBuildKit}
}

// agentInfoFor is the hello this agent sends, with the drivers its runner offers.
func agentInfoFor(runner BuildRunner) *agentpb.AgentInfo {
	info := LocalAgentInfo()
	info.BuildDrivers = advertisedDrivers(runner)
	return info
}

// checkRunnerDriver refuses a dispatched build whose driver this node does not run, before it is accepted.
func checkRunnerDriver(runner BuildRunner, driver string) error {
	want := driverName(driver)
	for _, have := range advertisedDrivers(runner) {
		if strings.EqualFold(have, want) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrAgentLacksBuildDriver, want)
}
