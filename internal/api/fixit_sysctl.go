package api

import (
	"context"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/hostsysctl"
)

// hostSysctl is replaced by tests; production writes the real host.
var hostSysctl = hostsysctl.System()

// sysctlFix raises the limits to the same floors the doctor check uses.
func (rt *Router) sysctlFix(hostFn func() fixit.HostEnv) fixit.Fix {
	// ref: e0004e915a0a
	return fixit.SysctlFix(fixit.SysctlDeps{
		Host: hostFn,
		Plan: func(ctx context.Context) ([]hostsysctl.Change, error) {
			th := rt.hostReadinessThresholds(ctx)
			return hostSysctl.Plan([]hostsysctl.Target{
				{Name: hostdiag.CheckMaxMapCount, Floor: th.MapCount},
				{Name: hostdiag.CheckInotifyWatches, Floor: th.InotifyWatches},
				{Name: hostdiag.CheckInotifyInstance, Floor: th.InotifyInstances},
			})
		},
		Apply: func(changes []hostsysctl.Change) error { return hostSysctl.Apply(changes) },
	})
}
