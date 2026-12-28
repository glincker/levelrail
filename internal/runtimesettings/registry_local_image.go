package runtimesettings

import "strconv"

// KeyLocalImageMaxBytes caps an image built elsewhere and uploaded to the server.
const KeyLocalImageMaxBytes = "build.local_image_max_bytes"

const (
	localImageBytesFloor   = 1 << 20
	localImageBytesCeiling = 1 << 40
)

func init() {
	// ref: cdc3abf9bb53
	registerLimit(Definition{
		Key: KeyLocalImageMaxBytes, Category: CategoryDeploys, Default: strconv.Itoa(8 << 30), Env: "APP_LOCAL_IMAGE_MAX_BYTES", Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "Locally built image size limit",
		Description: "Largest image, unpacked, that deploy --build-local may upload to this server; a bigger one is refused with HTTP 413. Between 1 MiB and 1 TiB. A change applies to the next upload.",
	}, localImageBytesFloor, localImageBytesCeiling)
}
