package runtimesettings

// KeyImageGrowthWarnPercent is how much an image may grow between deploys before the receipt flags it.
const KeyImageGrowthWarnPercent = "deploy.image_growth_warn_percent"

func init() {
	// ref: 2bee120991d8
	registerLimit(Definition{
		Key: KeyImageGrowthWarnPercent, Category: CategoryDeploys, Default: "50", Env: "APP_DEPLOY_IMAGE_GROWTH_WARN_PERCENT", Apply: ApplyLive,
		Title:       "Image growth warning",
		Description: "The deploy receipt flags an image that grew by at least this percent since the previous successful deploy, from 1 to 100000.",
	}, 1, 100000)
}
