package runtimesettings

// KeyBuildSettingValueMaxBytes caps each per-app build setting value.
const KeyBuildSettingValueMaxBytes = "builds.setting_value_max_bytes"

func init() {
	registerLimit(Definition{
		Key: KeyBuildSettingValueMaxBytes, Category: CategoryDeploys, Default: "128", Env: "APP_BUILD_SETTING_VALUE_MAX_BYTES", Apply: ApplyLive,
		Title:       "Build setting length",
		Description: "Longest Dockerfile path, target stage or provider an app's build settings may store. From 16 to 1024. Checked when the settings are saved.",
	}, 16, 1024)
}

// Keys capping a per-app Dockerfile override and source patches.
const (
	KeyBuildOverrideMaxBytes = "builds.dockerfile_override_max_bytes"
	KeyBuildPatchMaxCount    = "builds.patch_max_count"
	KeyBuildPatchMaxBytes    = "builds.patch_max_bytes"
)

func init() {
	registerLimit(Definition{
		Key: KeyBuildOverrideMaxBytes, Category: CategoryDeploys, Default: "65536", Env: "APP_BUILD_OVERRIDE_MAX_BYTES", Apply: ApplyLive,
		Title:       "Dockerfile override size",
		Description: "Largest Dockerfile override, in bytes, an app may store to replace its repository Dockerfile. From 1024 to 1048576. Checked when it is saved.",
	}, 1024, 1<<20)
	registerLimit(Definition{
		Key: KeyBuildPatchMaxCount, Category: CategoryDeploys, Default: "10", Env: "APP_BUILD_PATCH_MAX_COUNT", Apply: ApplyLive,
		Title:       "Source patches per app",
		Description: "How many ordered source patches an app may store. From 0 to 100. Checked when they are saved.",
	}, 0, 100)
	registerLimit(Definition{
		Key: KeyBuildPatchMaxBytes, Category: CategoryDeploys, Default: "131072", Env: "APP_BUILD_PATCH_MAX_BYTES", Apply: ApplyLive,
		Title:       "Source patch size",
		Description: "Largest single source patch, in bytes. From 1024 to 4194304. Checked when it is saved.",
	}, 1024, 4<<20)
}
