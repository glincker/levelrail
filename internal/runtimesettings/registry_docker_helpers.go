package runtimesettings

// KeyDockerHelperRemoveTimeout bounds the removal of a short-lived helper container.
const KeyDockerHelperRemoveTimeout = "docker.helper_remove_timeout_seconds"

func init() {
	// ref: d88ce339e79d
	registerLimit(Definition{
		Key: KeyDockerHelperRemoveTimeout, Category: CategoryDeploys, Default: "30", Env: "LEVELRAIL_HELPER_REMOVE_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Helper container removal time limit",
		Description: "Longest the removal of a backup, restore, pipeline or reconcile helper container may take, from 1 to 600 seconds.",
	}, 1, 600)
}
