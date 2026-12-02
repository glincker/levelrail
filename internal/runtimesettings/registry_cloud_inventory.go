package runtimesettings

// KeyCloudInventoryMaxItems caps one Azure or Google Cloud resource listing.
const KeyCloudInventoryMaxItems = "cloud_inventory.max_items"

// KeyCloudInventoryAzureMaxGroups turns on subscription-wide Azure listings and caps the groups read.
const KeyCloudInventoryAzureMaxGroups = "cloud_inventory.azure_max_groups"

func init() {
	registerLimit(Definition{
		Key: KeyCloudInventoryAzureMaxGroups, Category: CategorySecurity, Default: "0", Apply: ApplyLive,
		Title:       "Azure listing: resource groups",
		Description: "0 lists only the credential's own resource group. A number above 0 lists the whole subscription, from at most that many resource groups. From 0 to 500. The next request uses a changed value.",
	}, 0, 500)
	registerLimit(Definition{
		Key: KeyCloudInventoryMaxItems, Category: CategorySecurity, Default: "500", Apply: ApplyLive,
		Title:       "Cloud resource listing cap",
		Description: "Most items one Azure or Google Cloud listing returns per resource type; the response says when more existed. From 10 to 5000. The next request uses a changed value.",
	}, 10, 5000)
}
