package runtimesettings

// Registered keys for the security and backup dashboard widgets.
const (
	KeyDashboardCertWindowDays = "dashboards.cert_expiry_window_days"
	KeyDashboardFindingsApps   = "dashboards.findings_max_apps"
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
}
