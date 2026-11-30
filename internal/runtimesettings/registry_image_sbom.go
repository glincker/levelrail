package runtimesettings

// Settings for generating an SBOM of a prebuilt image at deploy time.
const (
	KeyImageSBOMEnabled    = "supply_chain.image_sbom_enabled"
	KeyImageSBOMMaxMB      = "supply_chain.image_sbom_max_mb"
	KeyImageSBOMTimeoutSec = "supply_chain.image_sbom_timeout_seconds"
)

func init() {
	Register(Definition{
		Key: KeyImageSBOMEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_SUPPLYCHAIN_IMAGE_SBOM", Apply: ApplyLive,
		Title:       "SBOM and scan for image deploys",
		Description: "Off by default. When on, an app that has scanning enabled gets an SBOM generated from its prebuilt registry image at deploy time, then scanned and gated like a build. The scanner container pulls the image anonymously, so images behind a registry credential are skipped. A busy host skips generation.",
	})
	Register(Definition{
		Key: KeyImageSBOMMaxMB, Category: CategorySecurity, Kind: KindInt, Default: "16",
		Env: "APP_SUPPLYCHAIN_IMAGE_SBOM_MAX_MB", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 64),
		Title:       "Largest image SBOM (MB)",
		Description: "An SBOM larger than this is discarded and counted as a failed generation.",
	})
	Register(Definition{
		Key: KeyImageSBOMTimeoutSec, Category: CategorySecurity, Kind: KindInt, Default: "180",
		Env: "APP_SUPPLYCHAIN_IMAGE_SBOM_TIMEOUT_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(10, 1800),
		Title:       "Image SBOM timeout (seconds)",
		Description: "How long generating one image SBOM may take, including the image pull inside the scanner container.",
	})
}
