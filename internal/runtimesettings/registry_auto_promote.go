package runtimesettings

// Auto-promote sweep settings.
const (
	KeyAutoPromoteInterval    = "environments.auto_promote_interval"
	KeyAutoPromoteMinSoak     = "environments.auto_promote_min_soak"
	KeyAutoPromoteTickTimeout = "environments.auto_promote_tick_timeout"
	KeyAutoPromoteMaxAttempts = "environments.auto_promote_max_attempts"
)

func init() {
	// ref: 926b6e4ebd56
	Register(Definition{
		Key: KeyAutoPromoteMaxAttempts, Category: CategoryDeploys, Kind: KindInt, Default: "3",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 20),
		Title:       "Auto-promote attempts per release",
		Description: "How many times one release is tried when the registry or a signature check fails for now, from 1 to 20.",
	})
	Register(Definition{
		Key: KeyAutoPromoteInterval, Category: CategoryDeploys, Kind: KindString, Default: "60s",
		Apply: ApplyLive, CheckValue: checkNonNegativeDuration,
		Title:       "Auto-promote check interval",
		Description: "How often apps with auto-promote on are checked, such as 60s. 0s pauses automatic promotion.",
	})
	Register(Definition{
		Key: KeyAutoPromoteMinSoak, Category: CategoryDeploys, Kind: KindString, Default: "10m",
		Apply: ApplyLive, CheckValue: checkNonNegativeDuration,
		Title:       "Auto-promote minimum soak",
		Description: "How long a new release must stay healthy before it is promoted automatically. The longer of this and the promotion soak gate wins.",
	})
	Register(Definition{
		Key: KeyAutoPromoteTickTimeout, Category: CategoryDeploys, Kind: KindString, Default: "2m",
		Apply: ApplyLive, CheckValue: checkNonNegativeDuration,
		Title:       "Auto-promote check timeout",
		Description: "Longest one automatic promotion check may run before it is abandoned until the next one.",
	})
}
