package runtimesettings

// KeyAppsImageCheckTimeout bounds the registry lookup made before an app's image is changed.
const KeyAppsImageCheckTimeout = "apps.image_check_timeout_seconds"

func init() {
	// ref: c9764624f79d
	Register(Definition{
		Key: KeyAppsImageCheckTimeout, Category: CategoryDeploys, Kind: KindInt, Default: "5",
		Env: "APP_IMAGE_CHECK_TIMEOUT_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 60),
		Title:       "Image check timeout",
		Description: "How long, in seconds, an app update waits for the registry to confirm a new image tag. A registry that does not answer in time does not block the save.",
	})
}
