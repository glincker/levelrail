package instantundo

// Code names why a release may not be parked, thawed or kept.
type Code string

// Refusal codes.
const (
	CodeDisabled       Code = "disabled"
	CodeCannotPause    Code = "cannot_pause"
	CodeSpread         Code = "spread_across_nodes"
	CodeStopped        Code = "app_stopped"
	CodeWorker         Code = "worker_or_job"
	CodeHostPorts      Code = "fixed_host_ports"
	CodeVolumes        Code = "stateful_volumes"
	CodeStopFirst      Code = "stop_first_rollout"
	CodeSidecars       Code = "sidecars_or_egress"
	CodeSchemaBreaking Code = "schema_breaking"
	CodeSchemaUnknown  Code = "schema_unknown"
	CodeMigration      Code = "unverified_migration"
	CodeNoRelease      Code = "no_previous_release"
	CodeIncomplete     Code = "replicas_incomplete"
	CodeNotDrained     Code = "not_drained"
	CodeNotPaused      Code = "not_paused"
	CodeConfigChanged  Code = "config_changed"
	CodeOtherTarget    Code = "other_target"
	CodeExpired        Code = "window_expired"
	CodeSuperseded     Code = "superseded"
	CodeMemoryUnknown  Code = "memory_unknown"
	CodeNoSwap         Code = "no_swap"
	CodeSwapFull       Code = "swap_full"
	CodeLowMemory      Code = "low_memory"
)

// Refusal is one reason with a sentence the UI can show.
type Refusal struct {
	Code    Code
	Message string
}

// Memory is the host reading in bytes. A zero Total means it was not measured.
type Memory struct {
	Total      int64
	Available  int64
	SwapActive bool
	SwapFree   int64
}

// Floor is the available memory the host must keep.
func (c Config) Floor(total int64) int64 {
	// ref: 523406ca9f1e
	return max(c.MinAvailableBytes, total/100*int64(c.MinAvailablePercent))
}

// ParkHeadroom checks that a release holding resident bytes fits in swap and
// that the host is not already under its floor.
func ParkHeadroom(c Config, m Memory, resident int64) []Refusal {
	switch {
	case m.Total <= 0 || resident <= 0:
		return []Refusal{{CodeMemoryUnknown, "memory use could not be measured"}}
	case !m.SwapActive:
		return []Refusal{{CodeNoSwap, "the host has no swap to hold the old release"}}
	}
	var out []Refusal
	if m.SwapFree-resident < c.SwapReserveBytes {
		out = append(out, Refusal{CodeSwapFull, "swap has no room for the old release"})
	}
	if m.Available < c.Floor(m.Total) {
		out = append(out, Refusal{CodeLowMemory, "the host is low on memory"})
	}
	return out
}

// ThawHeadroom checks that the swapped out part of a parked release (footprint
// minus what is still resident) can come back without crossing the floor.
func ThawHeadroom(c Config, m Memory, footprint, resident int64) []Refusal {
	if m.Total <= 0 || footprint <= 0 {
		return []Refusal{{CodeMemoryUnknown, "memory use could not be measured"}}
	}
	if m.Available-max(footprint-resident, 0) < c.Floor(m.Total) {
		return []Refusal{{CodeLowMemory, "not enough free memory to thaw the old release"}}
	}
	return nil
}
