package runtimesettings

// KeyNodesPatchSafetyTimeout bounds the database backups taken before a patch run.
const KeyNodesPatchSafetyTimeout = "nodes.patch_safety_timeout"

func init() {
	// ref: 2ce5f2fdb39c
	Register(Definition{
		Key: KeyNodesPatchSafetyTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "30m",
		Env: "APP_NODE_PATCH_SAFETY_TIMEOUT", Apply: ApplyLive,
		Title:       "Backup before patching time limit",
		Description: "How long the database backups taken before a patch run may take. When it runs out the patch does not start.",
	})
}
