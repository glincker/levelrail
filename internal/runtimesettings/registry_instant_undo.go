package runtimesettings

// KeyDeployInstantUndo keeps the previous release stopped for a fast rollback.
const KeyDeployInstantUndo = "deploy.instant_undo"

func init() {
	// ref: d0c6c19592b3
	Register(Definition{
		Key: KeyDeployInstantUndo, Category: CategoryDeploys, Kind: KindBool, Default: "false",
		Env: "APP_INSTANT_UNDO_ENABLED", Apply: ApplyLive,
		Title:       "Instant undo",
		Description: "Keeps the previous release container stopped instead of removing it, so rolling back to it only has to start it. Apps with writable volumes, fixed host ports, sidecars, a database or a pre-deploy hook are left out, and a changed config or secret recreates the container. Off by default.",
	})
}
