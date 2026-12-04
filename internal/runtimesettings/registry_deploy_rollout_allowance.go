package runtimesettings

// KeyDeployRolloutAllowanceSeconds is the time an owned deploy may run beyond its build timeout.
const KeyDeployRolloutAllowanceSeconds = "deploy.rollout_allowance_seconds"

func init() {
	// ref: 67aaf188e090
	registerLimit(Definition{
		Key: KeyDeployRolloutAllowanceSeconds, Category: CategoryDeploys, Default: "900", Env: "APP_DEPLOY_ROLLOUT_ALLOWANCE_SECONDS", Apply: ApplyLive,
		Title:       "Deploy time allowance beyond the build timeout",
		Description: "Seconds a deploy may keep working after its build timeout, covering fetch and rollout, before it is failed as stalled. Time spent waiting to build does not count. 0 never fails a deploy for running long; a change applies to the next check.",
	}, 0, 86400)
}
