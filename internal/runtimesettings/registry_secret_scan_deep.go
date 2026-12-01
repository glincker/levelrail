package runtimesettings

// Deeper deploy-time secret scan. It is off by default.
const (
	KeyDeployImageConfigScan  = "deploy.image_config_scan"      //nolint:gosec // setting key, not a credential
	KeyDeployHistoryScanDepth = "deploy.git_history_scan_depth" //nolint:gosec // setting key, not a credential
)

func init() {
	Register(Definition{
		Key: KeyDeployImageConfigScan, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_DEPLOY_IMAGE_CONFIG_SCAN", Apply: ApplyLive,
		Title:       "Scan image config for secrets",
		Description: "Off by default. When on, an image deploy also checks the image's baked-in environment values and build history lines for credentials, using the app's secret scan policy. Findings show short fingerprints only. Layers are not read, and an image that is not on the host yet is skipped.",
	})
	Register(Definition{
		Key: KeyDeployHistoryScanDepth, Category: CategorySecurity, Kind: KindInt, Default: "0",
		Env: "APP_DEPLOY_GIT_HISTORY_SCAN_DEPTH", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 1000),
		Title:       "Git history scan depth",
		Description: "How many recent commits a git deploy scans for credentials that a later commit removed. 0 turns it off. A shallow clone cannot be checked and is skipped, never reported as clean. Uses the app's secret scan policy.",
	})
}
