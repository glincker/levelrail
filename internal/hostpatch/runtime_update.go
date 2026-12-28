package hostpatch

import (
	"fmt"
	"strings"
)

// Preflight check states.
const (
	CheckOK    = "ok"
	CheckWarn  = "warn"
	CheckBlock = "block"
)

// RuntimeCheck is one preflight finding before a container runtime update.
type RuntimeCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// RuntimeFacts is what the preflight judges.
type RuntimeFacts struct {
	Systemd          bool
	LiveRestoreKnown bool
	LiveRestore      bool
	// NoRestart names running containers that would stay down after a daemon restart.
	NoRestart      []string
	ContainersRead bool
	FreeBytes      int64
	MinFreeBytes   int64
}

// RuntimeOnly keeps the container runtime packages.
func RuntimeOnly(all []Package) []Package {
	// ref: 8255b80f27d5
	out := []Package{}
	for _, p := range all {
		if p.ContainerRuntime {
			out = append(out, p)
		}
	}
	return out
}

// RuntimePreflight judges whether updating the runtime is safe, blocking when unsure.
func RuntimePreflight(f RuntimeFacts) []RuntimeCheck {
	add := func(out []RuntimeCheck, name, status, msg string) []RuntimeCheck {
		return append(out, RuntimeCheck{Name: name, Status: status, Message: msg})
	}
	var out []RuntimeCheck
	if f.Systemd {
		out = add(out, "systemd", CheckOK, "the update runs in its own systemd unit and survives a Docker restart")
	} else {
		out = add(out, "systemd", CheckBlock, "the control plane does not run under systemd, so a Docker restart could cut the update short")
	}
	liveRestore := f.LiveRestoreKnown && f.LiveRestore
	switch {
	case liveRestore:
		out = add(out, "live_restore", CheckOK, "live-restore is on, containers keep running through the update")
	case !f.LiveRestoreKnown:
		out = add(out, "live_restore", CheckWarn, "live-restore could not be read, assume every container restarts")
	default:
		out = add(out, "live_restore", CheckWarn, "live-restore is off, every container restarts during the update")
	}
	switch {
	case !f.ContainersRead:
		out = add(out, "restart_policy", CheckBlock, "the running containers could not be read")
	case len(f.NoRestart) > 0 && !liveRestore:
		out = add(out, "restart_policy", CheckBlock, "these containers have no restart policy and would stay down: "+strings.Join(f.NoRestart, ", "))
	default:
		out = add(out, "restart_policy", CheckOK, "running containers come back after the update")
	}
	if f.FreeBytes < f.MinFreeBytes {
		out = add(out, "disk", CheckBlock, fmt.Sprintf("%d MiB free, %d MiB needed", f.FreeBytes>>20, f.MinFreeBytes>>20))
	} else {
		out = add(out, "disk", CheckOK, fmt.Sprintf("%d MiB free", f.FreeBytes>>20))
	}
	return out
}

// RuntimeBlocked reports whether any check refuses the update.
func RuntimeBlocked(checks []RuntimeCheck) bool {
	for _, c := range checks {
		if c.Status == CheckBlock {
			return true
		}
	}
	return false
}
