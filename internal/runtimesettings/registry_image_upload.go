package runtimesettings

import "time"

// Limits for uploading a docker save archive.
const (
	KeyImageUploadMaxBytes = "images.upload_max_bytes"
	KeyImageUploadTimeout  = "images.upload_timeout"
)

func init() {
	// ref: e781afa3a648
	Register(Definition{
		Key: KeyImageUploadMaxBytes, Category: CategoryDeploys, Kind: KindInt, Default: "4294967296",
		Env: "APP_IMAGE_UPLOAD_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(1<<20, 1<<40),
		Title:       "Image upload size limit",
		Description: "Largest docker save archive in bytes that can be uploaded. The archive is kept on disk while it loads.",
	})
	Register(Definition{
		Key: KeyImageUploadTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "30m",
		Env: "APP_IMAGE_UPLOAD_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 6*time.Hour),
		Title:       "Upload time limit",
		Description: "Longest one upload may take, including loading an image archive. It applies to image, source, file and import uploads.",
	})
}
