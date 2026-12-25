package runtimesettings

// Keys for watching and copying images pulled from outside registries.
const (
	KeyImagesUpstreamCheckInterval = "images.upstream_check_interval"
	KeyImagesUpstreamCheckGap      = "images.upstream_check_gap"
	KeyImagesKeepTimeout           = "images.keep_timeout"
)

func init() {
	// ref: 07b058724961
	Register(Definition{
		Key: KeyImagesUpstreamCheckInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "24h", Apply: ApplyLive,
		Title:       "Outside image check interval",
		Description: "How often each registry is asked whether the exact image an app runs still exists. 0 turns the check off.",
	})
	Register(Definition{
		Key: KeyImagesUpstreamCheckGap, Category: CategoryDeploys, Kind: KindDuration, Default: "10m", Apply: ApplyLive,
		Title:       "Shortest time between two checks of one image",
		Description: "Check now skips images checked more recently than this, so registry rate limits are not used up.",
	})
	Register(Definition{
		Key: KeyImagesKeepTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "30m", Apply: ApplyLive,
		Title:       "Time limit for keeping one image copy",
		Description: "A pull and push that takes longer than this is stopped and no copy is recorded.",
	})
}
