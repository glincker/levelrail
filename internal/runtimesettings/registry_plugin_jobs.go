package runtimesettings

// Plugin install job limits. Env values only seed the defaults.
const (
	KeyPluginInstallJobRetentionMinutes = "plugins.install_job_retention_minutes"
	KeyPluginInstallMaxConcurrent       = "plugins.install_max_concurrent"
	KeyPluginInstallJobListLimit        = "plugins.install_job_list_limit"
	KeyPluginInstallPullMinutes         = "plugins.install_pull_minutes"
	KeyPluginOrphanAgeHours             = "plugins.orphan_min_age_hours"
)

func init() {
	// ref: 1895ea2649c1
	cat := CategoryExperimental
	registerLimit(Definition{
		Key: KeyPluginInstallJobRetentionMinutes, Category: cat, Default: "60", Env: "APP_PLUGIN_INSTALL_JOB_RETENTION_MINUTES", Apply: ApplyLive,
		Title:       "Plugin installs: keep finished jobs (minutes)",
		Description: "How long a finished plugin install job stays readable before it is dropped from memory, from 1 to 10080.",
	}, 1, 10080)
	registerLimit(Definition{
		Key: KeyPluginInstallMaxConcurrent, Category: cat, Default: "2", Env: "APP_PLUGIN_INSTALL_MAX_CONCURRENT", Apply: ApplyLive,
		Title:       "Plugin installs: most at once",
		Description: "Most plugin install jobs that may run at the same time. Further starts are refused until one ends, from 1 to 16.",
	}, 1, 16)
	registerLimit(Definition{
		Key: KeyPluginInstallPullMinutes, Category: cat, Default: "10", Env: "APP_PLUGIN_INSTALL_PULL_MINUTES", Apply: ApplyLive,
		Title:       "Plugin installs: image download limit",
		Description: "Longest time in minutes one install or update may spend on downloading the plugin's image, from 1 to 120. After that the change is undone.",
	}, 1, 120)
	registerLimit(Definition{
		Key: KeyPluginInstallJobListLimit, Category: cat, Default: "20", Env: "APP_PLUGIN_INSTALL_JOB_LIST_LIMIT", Apply: ApplyLive,
		Title:       "Plugin installs: recent jobs listed",
		Description: "Most recent install jobs the list call returns, from 1 to 200.",
	}, 1, 200)
	registerLimit(Definition{
		Key: KeyPluginOrphanAgeHours, Category: cat, Default: "24", Env: "APP_PLUGIN_ORPHAN_MIN_AGE_HOURS", Apply: ApplyLive,
		Title:       "Plugins: leftover cleanup age (hours)",
		Description: "How old leftover files of a plugin with no installed record must be before the startup sweep removes them, from 1 to 720.",
	}, 1, 720)
}
