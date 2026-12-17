package runtimesettings

// Caps for the container file manager. Megabytes keep the values readable.
const (
	KeyContainerFilesDownloadMaxMB  = "container_files.download_max_mb"
	KeyContainerFilesListScanMB     = "container_files.list_scan_mb"
	KeyContainerFilesUploadMaxMB    = "container_files.upload_max_mb"
	KeyContainerFilesListMaxEntries = "container_files.list_max_entries"

	KeyContainerFilesUploadConcurrency = "container_files.upload_concurrency"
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
		Key: KeyContainerFilesListMaxEntries, Category: CategorySecurity, Kind: KindInt, Default: "5000",
		Apply: ApplyLive, CheckValue: intRangeCheck(100, 100000),
		Title:       "Container files: entries per folder",
		Description: "How many entries one folder listing returns before it shows only the first ones, from 100 to 100000.",
	})
	Register(Definition{
		Key: KeyContainerFilesUploadMaxMB, Category: CategorySecurity, Kind: KindInt, Default: "100",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 4096),
		Title:       "Container files: largest upload",
		Description: "Largest single file, in megabytes, that can be uploaded or saved into a running app container, from 1 to 4096. Bigger files are refused.",
	})
	Register(Definition{
		Key: KeyContainerFilesUploadConcurrency, Category: CategorySecurity, Kind: KindInt, Default: "2",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 32),
		Title:       "Container files: uploads at once",
		Description: "How many container file uploads the control plane handles at the same time, from 1 to 32. Extra ones are asked to retry.",
	})
}
