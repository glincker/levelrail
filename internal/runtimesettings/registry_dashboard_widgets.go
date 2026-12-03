package runtimesettings

// Registered keys for the security and backup dashboard widgets.
const (
	KeyDashboardCertWindowDays = "dashboards.cert_expiry_window_days"
	KeyDashboardFindingsApps   = "dashboards.findings_max_apps"

	KeyDashboardCloudTimeout     = "dashboards.cloud_resources_timeout_seconds"
	KeyDashboardCloudConcurrency = "dashboards.cloud_resources_concurrency"
	KeyDashboardCloudAccounts    = "dashboards.cloud_resources_max_accounts"
	KeyDashboardCloudRegions     = "dashboards.cloud_resources_regions"
	KeyDashboardCloudMaxRegions  = "dashboards.cloud_resources_max_regions"

	// CloudRegionsDefault reads only an account's default region; CloudRegionsAllowed reads its configured region list.
	CloudRegionsDefault = "default"
	CloudRegionsAllowed = "allowed"
)

func init() {
	registerLimit(Definition{
		Key: KeyDashboardCertWindowDays, Category: CategorySecurity, Default: "30", Apply: ApplyLive,
		Title:       "Expiring certificates window",
		Description: "Days ahead the dashboard certificate widget lists certificates that expire. From 1 to 365. The next request uses a changed value.",
	}, 1, 365)
	registerLimit(Definition{
		Key: KeyDashboardFindingsApps, Category: CategorySecurity, Default: "500", Apply: ApplyLive,
		Title:       "Findings widget app cap",
		Description: "Most live apps the dashboard findings widget reads scan results for; the rest are left out and the widget says so. From 10 to 5000. The next request uses a changed value.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyDashboardCloudTimeout, Category: CategorySecurity, Default: "10", Apply: ApplyLive,
		Title:       "Cloud resources widget timeout",
		Description: "Seconds the cloud resources widget waits for one cloud account before it reports that account as unreachable. From 1 to 120. The next request uses a changed value.",
	}, 1, 120)
	registerLimit(Definition{
		Key: KeyDashboardCloudConcurrency, Category: CategorySecurity, Default: "4", Apply: ApplyLive,
		Title:       "Cloud resources widget concurrency",
		Description: "Most cloud accounts the cloud resources widget reads at the same time. From 1 to 16. The next request uses a changed value.",
	}, 1, 16)
	registerLimit(Definition{
		Key: KeyDashboardCloudAccounts, Category: CategorySecurity, Default: "50", Apply: ApplyLive,
		Title:       "Cloud resources widget account cap",
		Description: "Most cloud accounts the cloud resources widget lists; the rest are left out and the widget says so. From 1 to 500. The next request uses a changed value.",
	}, 1, 500)
	Register(Definition{
		Key: KeyDashboardCloudRegions, Category: CategorySecurity, Kind: KindString, Default: CloudRegionsDefault, Apply: ApplyLive,
		AllowedStrings: []string{CloudRegionsDefault, CloudRegionsAllowed},
		Title:          "Cloud resources widget regions",
		Description:    "Which regions the cloud resources widget reads per account: default (the account's default region only) or allowed (the regions in the account's allowed regions list, falling back to the default region when it has none). No region discovery call is made. The next request uses a changed value.",
	})
	registerLimit(Definition{
		Key: KeyDashboardCloudMaxRegions, Category: CategorySecurity, Default: "5", Apply: ApplyLive,
		Title:       "Cloud resources widget region cap",
		Description: "Most regions the cloud resources widget reads per account when the regions policy is allowed; the rest are left out. From 1 to 20. The next request uses a changed value.",
	}, 1, 20)
}
