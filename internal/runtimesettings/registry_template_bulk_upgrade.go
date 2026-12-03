package runtimesettings

// KeyTemplateBulkUpgradeMaxApps caps how many apps one bulk template upgrade may start.
const KeyTemplateBulkUpgradeMaxApps = "templates.bulk_upgrade_max_apps"

func init() {
	registerLimit(Definition{
		Key: KeyTemplateBulkUpgradeMaxApps, Category: CategoryDeploys, Default: "10", Env: "APP_TEMPLATE_BULK_UPGRADE_MAX_APPS", Apply: ApplyLive,
		Title:       "Template upgrades: most apps per bulk request",
		Description: "Most apps one bulk template upgrade (POST /api/v1/template-upgrades/bulk) may start; a bigger selection is refused and nothing runs. From 1 to 100. The next request uses a changed value.",
	}, 1, 100)
}

// KeyTemplateUpgradeRunHistory bounds how many upgrade runs are kept per app.
const KeyTemplateUpgradeRunHistory = "templates.upgrade_run_history"

func init() {
	registerLimit(Definition{
		Key: KeyTemplateUpgradeRunHistory, Category: CategoryDeploys, Default: "20", Env: "APP_TEMPLATE_UPGRADE_RUN_HISTORY", Apply: ApplyLive,
		Title:       "Template upgrades: runs kept per app",
		Description: "How many template upgrade runs are kept for each app; older ones are removed when a new upgrade starts. From 1 to 500.",
	}, 1, 500)
}
