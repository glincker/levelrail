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
		Plan: func(ctx context.Context) ([]fixit.SysctlChange, error) {
			th := rt.hostReadinessThresholds(ctx)
			planned, err := hostSysctl.Plan([]hostsysctl.Target{
				{Name: hostdiag.CheckMaxMapCount, Floor: th.MapCount},
				{Name: hostdiag.CheckInotifyWatches, Floor: th.InotifyWatches},
				{Name: hostdiag.CheckInotifyInstance, Floor: th.InotifyInstances},
			})
			out := make([]fixit.SysctlChange, 0, len(planned))
			for _, c := range planned {
				out = append(out, fixit.SysctlChange{Name: c.Name, Old: c.Old, New: c.New, File: c.File,
					Command: hostdiag.SysctlFix(c.Name, c.New), Undo: c.Undo()})
			}
			return out, err
		},
		Apply: func(changes []fixit.SysctlChange) error {
			raise := make([]hostsysctl.Change, 0, len(changes))
			for _, c := range changes {
				raise = append(raise, hostsysctl.Change{Name: c.Name, Old: c.Old, New: c.New, File: c.File})
			}
			return hostSysctl.Apply(raise)
		},
	})
}
