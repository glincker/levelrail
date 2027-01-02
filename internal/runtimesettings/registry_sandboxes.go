package runtimesettings

// Sandbox limits. Env values only seed the defaults, edits apply live.
const (
	KeySandboxesMaxTTLSeconds      = "sandboxes.max_ttl_seconds"
	KeySandboxesDefaultTTLSeconds  = "sandboxes.default_ttl_seconds"
	KeySandboxesMaxActivePerUser   = "sandboxes.max_active_per_user"
	KeySandboxesMaxActiveTotal     = "sandboxes.max_active_total"
	KeySandboxesSweepIntervalSecs  = "sandboxes.sweep_interval_seconds"
	KeySandboxesExpiryWarnSeconds  = "sandboxes.expiry_warn_seconds"
	sandboxesSweepCeilingSeconds   = 24 * 3600
	sandboxesMaxTTLCeilingSeconds  = 30 * 24 * 3600
	sandboxesMaxActiveCeilingCount = 10000
)

func init() {
	// ref: 0f6d84041739
	Register(Definition{
		Key: KeySandboxesMaxTTLSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "604800",
		Env: "APP_SANDBOXES_MAX_TTL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(60, sandboxesMaxTTLCeilingSeconds),
		Title:       "Sandboxes: maximum lifetime",
		Description: "Longest lifetime in seconds a sandbox may have from now, at creation and on every extend, from 60 to 2592000.",
	})
	Register(Definition{
		Key: KeySandboxesDefaultTTLSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "28800",
		Env: "APP_SANDBOXES_DEFAULT_TTL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(60, sandboxesMaxTTLCeilingSeconds),
		Title:       "Sandboxes: default lifetime",
		Description: "Lifetime in seconds a new sandbox gets when the request names none. Capped by the maximum lifetime.",
	})
	Register(Definition{
		Key: KeySandboxesMaxActivePerUser, Category: CategoryDeploys, Kind: KindInt, Default: "5",
		Env: "APP_SANDBOXES_MAX_ACTIVE_PER_USER", Apply: ApplyLive, CheckValue: intRangeCheck(0, sandboxesMaxActiveCeilingCount),
		Title:       "Sandboxes: active per user",
		Description: "How many live sandboxes one user or token may own, from 0 to 10000. 0 means no per user limit.",
	})
	Register(Definition{
		Key: KeySandboxesMaxActiveTotal, Category: CategoryDeploys, Kind: KindInt, Default: "50",
		Env: "APP_SANDBOXES_MAX_ACTIVE_TOTAL", Apply: ApplyLive, CheckValue: intRangeCheck(0, sandboxesMaxActiveCeilingCount),
		Title:       "Sandboxes: active in total",
		Description: "How many live sandboxes the control plane keeps at once, from 0 to 10000. 0 means no limit.",
	})
	Register(Definition{
		Key: KeySandboxesSweepIntervalSecs, Category: CategoryDeploys, Kind: KindInt, Default: "60",
		Env: "APP_SANDBOXES_SWEEP_INTERVAL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(5, sandboxesSweepCeilingSeconds),
		Title:       "Sandboxes: expiry sweep interval",
		Description: "How often in seconds the control plane removes expired sandboxes, from 5 to 86400. Applies from the next pass.",
	})
	Register(Definition{
		Key: KeySandboxesExpiryWarnSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "3600",
		Env: "APP_SANDBOXES_EXPIRY_WARN_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, sandboxesMaxTTLCeilingSeconds),
		Title:       "Sandboxes: expiry warning",
		Description: "A sandbox that expires within this many seconds is listed under needs attention, from 0 to 2592000. 0 turns it off.",
	})
}
