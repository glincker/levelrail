package runtimesettings

// Registered keys for the app volume file manager.
const (
	KeyVolumeFileMaxUploadMB = "volumes.file_max_upload_mb"
	KeyVolumeFileListLimit   = "volumes.file_list_limit"
)

func init() {
	// ref: 8ce221b961ee
	registerLimit(Definition{
		Key: KeyVolumeFileMaxUploadMB, Category: CategoryObservability, Default: "64", Env: "APP_VOLUME_FILE_MAX_UPLOAD_MB", Apply: ApplyLive,
		Title:       "Volume file upload cap",
		Description: "Largest single file in MB the dashboard and CLI may upload to or edit in an app volume. From 1 to 4096. The next upload uses a changed value.",
	}, 1, 4096)
	registerLimit(Definition{
		Key: KeyVolumeFileListLimit, Category: CategoryObservability, Default: "1000", Env: "APP_VOLUME_FILE_LIST_LIMIT", Apply: ApplyLive,
		Title:       "Volume folder listing cap",
		Description: "Most entries one folder listing returns in the volume file manager; a longer folder is cut and marked truncated. From 10 to 10000. The next listing uses a changed value.",
	}, 10, 10000)
}
