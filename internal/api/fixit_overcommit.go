package api

import (
	"context"
	"fmt"
	"strconv"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/hostsysctl"
	"github.com/glincker/levelrail/internal/store"
)

const (
	overcommitFixID   = "host.overcommit.enable"
	overcommitCheckID = "host_overcommit"
	// overcommitFloor turns the kernel default 0 into 1. A host on strict mode 2 was set on purpose and is left alone.
	overcommitFloor = 1
)

// overcommitPlan is empty unless a Redis, Valkey or KeyDB database runs on this host and the kernel default is in place.
func (rt *Router) overcommitPlan(ctx context.Context) ([]fixit.SysctlChange, error) {
	// ref: d7af51f5e442
	if rt.databases == nil {
		return nil, nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	needed := false
	for _, d := range dbs {
		local := d.NodeID == "" || d.NodeID == rt.localNodeID
		// Dragonfly manages memory itself and prints no such warning.
		needed = needed || (local && d.Engine != store.EngineDragonfly && store.IsRedisFamily(d.Engine))
	}
	if !needed {
		return nil, nil
	}
	planned, err := hostSysctl.Plan([]hostsysctl.Target{{Name: hostsysctl.OvercommitMemory, Floor: overcommitFloor}})
	out := make([]fixit.SysctlChange, 0, len(planned))
	for _, c := range planned {
		out = append(out, fixit.SysctlChange{Name: c.Name, Old: c.Old, New: c.New, File: c.File,
			Command: hostdiag.SysctlFix(c.Name, c.New), Undo: c.Undo()})
	}
	return out, err
}

// overcommitFix is the one click answer to the Redis memory overcommit warning.
func (rt *Router) overcommitFix(hostFn func() fixit.HostEnv) fixit.Fix {
	f := fixit.SysctlFix(fixit.SysctlDeps{
		Host: hostFn,
		Plan: rt.overcommitPlan,
		Apply: func(changes []fixit.SysctlChange) error {
			raise := make([]hostsysctl.Change, 0, len(changes))
			for _, c := range changes {
				raise = append(raise, hostsysctl.Change{Name: c.Name, Old: c.Old, New: c.New, File: c.File})
			}
			return hostSysctl.Apply(raise)
		},
	})
	f.ID, f.CheckID = overcommitFixID, overcommitCheckID
	f.Title = "Allow memory overcommit for Redis"
	f.Why = "Redis and Valkey can fail to save to disk when the kernel refuses memory overcommit."
	return f
}

// doctorCheckOvercommit reports nothing unless the setting is what would trigger the warning.
func (rt *Router) doctorCheckOvercommit(ctx context.Context) []doctorCheckResource {
	if hostReadinessGOOS != "linux" {
		return nil
	}
	changes, err := rt.overcommitPlan(ctx)
	if len(changes) == 0 {
		if err != nil {
			return []doctorCheckResource{{Code: overcommitCheckID, Name: "Memory overcommit", Status: doctorStatusUnknown, Message: err.Error()}}
		}
		return nil
	}
	c := changes[0]
	return []doctorCheckResource{{
		Code: overcommitCheckID, Name: "Memory overcommit", Status: doctorStatusWarn,
		Message: c.Name + " is " + strconv.FormatInt(c.Old, 10) + ", Redis asks for 1",
		Fix:     c.Command,
	}}
}
