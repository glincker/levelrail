package runtimesettings

// KeyAppLinksMax caps the operator links one app can hold.
const KeyAppLinksMax = "resources.app_links_max"

func init() {
	// ref: 1aeeac1942b1
	registerLimit(Definition{
		Key: KeyAppLinksMax, Category: CategoryDeploys, Default: "10", Env: "APP_LINKS_MAX", Apply: ApplyLive,
		Title:       "Links per app",
		Description: "Most operator links one app can hold. From 1 to 50. Saved links are kept when the value is lowered.",
	}, 1, 50)
}
