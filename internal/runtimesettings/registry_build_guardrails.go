package runtimesettings

import "time"

// Keys of the build guardrail capacity math; they only change how limits are reported.
const (
	KeyGuardrailReserveFloorMB   = "build.guardrail_reserve_floor_mb"
	KeyGuardrailReservePercent   = "build.guardrail_reserve_percent"
	KeyGuardrailAppFloorMB       = "build.guardrail_app_floor_mb"
	KeyGuardrailMinBuildMB       = "build.guardrail_min_build_mb"
	KeyGuardrailCPUsPerSlot      = "build.guardrail_cpus_per_slot"
	KeyGuardrailSlotMaxLarge     = "build.guardrail_slot_max_large"
	KeyGuardrailSlotMaxDedicated = "build.guardrail_slot_max_dedicated"
	KeyGuardrailHardReserveMB    = "build.guardrail_hard_reserve_mb"
	KeyGuardrailSmallCPUs        = "build.guardrail_small_cpus"
	KeyGuardrailSmallMB          = "build.guardrail_small_memory_mb"
	KeyGuardrailLargeCPUs        = "build.guardrail_large_cpus"
	KeyGuardrailLargeMB          = "build.guardrail_large_memory_mb"
	KeyGuardrailHardTimeout      = "build.guardrail_hard_timeout"
	KeyGuardrailTimeoutSmall     = "build.guardrail_timeout_small"
	KeyGuardrailTimeoutMedium    = "build.guardrail_timeout_medium"
	KeyGuardrailTimeoutLarge     = "build.guardrail_timeout_large"
	KeyGuardrailTimeoutDedicated = "build.guardrail_timeout_dedicated"
)

const (
	guardrailMaxMB    = 1048576
	guardrailMaxCPUs  = 1024
	guardrailMaxSlots = 64
)

func init() {
	// ref: 3727f06e9e20
	for _, d := range []struct {
		key, env, def, title, desc string
		lo, hi                     int
	}{
		{KeyGuardrailReserveFloorMB, "APP_BUILD_RESERVE_FLOOR_MB", "768", "Build guardrails: reserve floor (MiB)", "Least memory kept back from builds for the system and control plane.", 0, guardrailMaxMB},
		{KeyGuardrailReservePercent, "APP_BUILD_RESERVE_PERCENT", "20", "Build guardrails: reserve percent", "Share of host memory kept back from builds when it is above the floor.", 0, 90},
		{KeyGuardrailAppFloorMB, "APP_BUILD_APP_FLOOR_MB", "128", "Build guardrails: memory per app without data (MiB)", "Memory reserved for an app with no limit and no measured use.", 0, guardrailMaxMB},
		{KeyGuardrailMinBuildMB, "APP_BUILD_MIN_MB", "1024", "Build guardrails: smallest useful build (MiB)", "Memory one build needs before another slot is offered.", 128, guardrailMaxMB},
		{KeyGuardrailCPUsPerSlot, "APP_BUILD_CPUS_PER_SLOT", "2", "Build guardrails: CPUs per build slot", "CPUs counted for each concurrent build in the safe range.", 1, guardrailMaxCPUs},
		{KeyGuardrailSlotMaxLarge, "APP_BUILD_TIER_SLOT_MAX_LARGE", "4", "Build guardrails: slots on a large server", "Most builds at once in the safe range of a large server.", 1, guardrailMaxSlots},
		{KeyGuardrailSlotMaxDedicated, "APP_BUILD_TIER_SLOT_MAX_DEDICATED", "8", "Build guardrails: slots on a dedicated builder", "Most builds at once in the safe range of a node that runs only builds.", 1, guardrailMaxSlots},
		{KeyGuardrailHardReserveMB, "APP_BUILD_HARD_RESERVE_MB", "512", "Build guardrails: hard reserve (MiB)", "Memory builds can never be given, on top of the control plane's own use.", 128, guardrailMaxMB},
		{KeyGuardrailSmallCPUs, "APP_BUILD_TIER_SMALL_CPUS", "2", "Build guardrails: small server CPUs", "A server with at most this many CPUs is small.", 1, guardrailMaxCPUs},
		{KeyGuardrailSmallMB, "APP_BUILD_TIER_SMALL_MB", "4096", "Build guardrails: small server memory (MiB)", "A server with less memory than this is small.", 0, guardrailMaxMB},
		{KeyGuardrailLargeCPUs, "APP_BUILD_TIER_LARGE_CPUS", "8", "Build guardrails: large server CPUs", "A large server has at least this many CPUs.", 1, guardrailMaxCPUs},
		{KeyGuardrailLargeMB, "APP_BUILD_TIER_LARGE_MB", "16384", "Build guardrails: large server memory (MiB)", "A large server has at least this much memory.", 0, guardrailMaxMB},
	} {
		registerLimit(Definition{Key: d.key, Category: CategoryDeploys, Default: d.def, Env: d.env, Apply: ApplyLive, Title: d.title, Description: d.desc}, d.lo, d.hi)
	}
	for _, d := range []struct{ key, env, def, title, desc string }{
		{KeyGuardrailHardTimeout, "APP_BUILD_HARD_TIMEOUT", "24h", "Build guardrails: timeout ceiling", "Longest build timeout reported as within the ceiling, up to 24h."},
		{KeyGuardrailTimeoutSmall, "APP_BUILD_TIMEOUT_SMALL", "20m", "Build guardrails: timeout on a small server", "Default build timeout of the safe range; twice this is still safe."},
		{KeyGuardrailTimeoutMedium, "APP_BUILD_TIMEOUT_MEDIUM", "30m", "Build guardrails: timeout on a medium server", "Default build timeout of the safe range; twice this is still safe."},
		{KeyGuardrailTimeoutLarge, "APP_BUILD_TIMEOUT_LARGE", "45m", "Build guardrails: timeout on a large server", "Default build timeout of the safe range; twice this is still safe."},
		{KeyGuardrailTimeoutDedicated, "APP_BUILD_TIMEOUT_DEDICATED", "60m", "Build guardrails: timeout on a dedicated builder", "Default build timeout of the safe range; twice this is still safe."},
	} {
		Register(Definition{
			Key: d.key, Category: CategoryDeploys, Kind: KindDuration, Default: d.def, Env: d.env, Apply: ApplyLive,
			CheckValue: durationRangeCheck(time.Minute, 24*time.Hour), Title: d.title, Description: d.desc,
		})
	}
}
