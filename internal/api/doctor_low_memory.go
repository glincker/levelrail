package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/hostswap"
	"github.com/glincker/levelrail/internal/profile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// lowMemoryProfile is a seam so tests can run without touching the process-wide profile.
var lowMemoryProfile = profile.Active

// doctorCheckLowMemory warns, never fails, on a small host that is not on the minimal profile.
func (rt *Router) doctorCheckLowMemory(ctx context.Context) doctorCheckResource {
	const code, name = "low_memory_host", "Low memory host"
	read := rt.doctorHostMemory
	if read == nil {
		read = func() (int64, int64, error) { return telemetry.HostMemoryBytes() }
	}
	total, _, err := read()
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "Host memory could not be read."}
	}
	floorMB := 1536
	if rt.runtimeSettings != nil {
		floorMB = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDoctorLowMemoryMB)
	}
	hostMB := int(total >> 20)
	if floorMB <= 0 || hostMB >= floorMB {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: fmt.Sprintf("%d MiB of memory, no low memory tuning needed.", hostMB)}
	}
	if lowMemoryProfile() == profile.Minimal {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: fmt.Sprintf("%d MiB of memory and the minimal profile is active.", hostMB)}
	}
	fix := "Set the profile to minimal, keep builds at one at a time (build.max_parallel 1)"
	if hostswap.Read("").Supported && hostswap.Read("").SwapBytes == 0 {
		fix += ", and add swap with the CLI command 'swap'."
	} else {
		fix += "."
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message:  fmt.Sprintf("This host has %d MiB of memory, under the %d MiB threshold, and the profile is not minimal. Idle apps and builds can crowd out the control plane.", hostMB, floorMB),
		Fix:      fix,
		DocsPath: "/low-scale",
	}
}
