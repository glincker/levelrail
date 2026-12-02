package runtimesettings

// KeyCloudInventoryMaxItems caps one Azure or Google Cloud resource listing.
const KeyCloudInventoryMaxItems = "cloud_inventory.max_items"

func init() {
	registerLimit(Definition{
		Key: KeyCloudInventoryMaxItems, Category: CategorySecurity, Default: "500", Apply: ApplyLive,
		Title:       "Cloud resource listing cap",
		Description: "Most items one Azure or Google Cloud listing returns per resource type; the response says when more existed. From 10 to 5000. The next request uses a changed value.",
	}, 10, 5000)
}
