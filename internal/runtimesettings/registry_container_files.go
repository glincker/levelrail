package runtimesettings

// Caps for the container file manager. Megabytes keep the values readable.
const (
	KeyContainerFilesDownloadMaxMB = "container_files.download_max_mb"
	KeyContainerFilesListScanMB    = "container_files.list_scan_mb"
	KeyContainerFilesUploadMaxMB   = "container_files.upload_max_mb"
)

func init() {
	// ref: 979144a3f4e5
	Register(Definition{
		Key: KeyContainerFilesDownloadMaxMB, Category: CategorySecurity, Kind: KindInt, Default: "100",
		Env: "APP_CONTAINER_FILES_DOWNLOAD_MAX_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 4096),
		Title:       "Container files: largest download",
		Description: "Largest single file, in megabytes, the dashboard may download from a running app container, from 1 to 4096. Bigger files are refused.",
	})
	Register(Definition{
		Key: KeyContainerFilesListScanMB, Category: CategorySecurity, Kind: KindInt, Default: "32",
		Env: "APP_CONTAINER_FILES_LIST_SCAN_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1024),
		Title:       "Container files: directory scan budget",
		Description: "How many megabytes of a directory archive one listing reads before it stops and marks the list as partial, from 1 to 1024.",
	})
	Register(Definition{
		Key: KeyContainerFilesUploadMaxMB, Category: CategorySecurity, Kind: KindInt, Default: "100",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 4096),
		Title:       "Container files: largest upload",
		Description: "Largest single file, in megabytes, that can be uploaded or saved into a running app container, from 1 to 4096. Bigger files are refused.",
	})
}
