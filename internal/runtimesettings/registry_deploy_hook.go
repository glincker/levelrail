package runtimesettings

import "time"

// KeyDeployHookTimeout bounds one pre or post deploy hook command.
const KeyDeployHookTimeout = "deploy.hook_timeout"

// Floor stops a typo from killing every migration; ceiling keeps a hung hook from holding a rollout for a day.
const (
	deployHookFloor   = 10 * time.Second
	deployHookCeiling = 6 * time.Hour
)

// ClampDeployHookTimeout forces an env seeded value into the validated range, which the seed path does not check.
func ClampDeployHookTimeout(d time.Duration) time.Duration {
	return min(max(d, deployHookFloor), deployHookCeiling)
}

func init() {
	// ref: 5dfbaa1e2e56
	Register(Definition{
		Key: KeyDeployHookTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "5m", Env: "APP_DEPLOY_HOOK_TIMEOUT", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(deployHookFloor, deployHookCeiling),
		Title:       "Deploy hook time limit",
		Description: "Longest a pre or post deploy hook (for example a database migration) may run before the deploy fails and the old version keeps serving. From 10s to 6h. The next deploy uses a changed value.",
	})
}
