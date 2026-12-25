package runtimesettings

// Setting keys for job health. Env names only seed the defaults.
const (
	KeyJobHealthMinRuns             = "job_health.min_runs"
	KeyJobHealthHeadroomPercent     = "job_health.headroom_percent"
	KeyJobHealthNearLimitPercent    = "job_health.near_limit_percent"
	KeyJobHealthMemoryStepPercent   = "job_health.memory_step_percent"
	KeyJobHealthMemoryServerPercent = "job_health.memory_server_percent"
	KeyJobHealthSlowerPercent       = "job_health.slower_percent"
	KeyJobHealthSlowerMinSeconds    = "job_health.slower_min_seconds"
	KeyJobHealthKillForgetRuns      = "job_health.kill_forget_runs"
	KeyJobHealthMinOverlaps         = "job_health.min_overlaps"
	KeyJobHealthListMax             = "job_health.list_max"
	KeyJobHealthRunConfirmMillis    = "job_health.run_confirm_millis"
	KeyJobHealthAttentionCache      = "job_health.attention_cache_seconds"
)

func init() {
	// ref: 291c7de2d898
	registerLimitInt(KeyJobHealthMinRuns, "APP_JOB_HEALTH_MIN_RUNS", "10", "Job health: runs before a suggestion", "Fewest recorded runs before a new limit is suggested for a scheduled job.", 2, 500)
	registerLimitInt(KeyJobHealthHeadroomPercent, "APP_JOB_HEALTH_HEADROOM_PERCENT", "25", "Job health: headroom", "Percent added above the longest seen run for a suggested timeout or warning.", 5, 500)
	registerLimitInt(KeyJobHealthNearLimitPercent, "APP_JOB_HEALTH_NEAR_LIMIT_PERCENT", "80", "Job health: close to the timeout", "A successful run this close to the timeout, in percent, shows the job can finish and only needs more time.", 10, 100)
	registerLimitInt(KeyJobHealthMemoryStepPercent, "APP_JOB_HEALTH_MEMORY_STEP_PERCENT", "50", "Job health: memory step", "Percent a job's memory limit is raised by after the runtime reported a memory kill.", 10, 400)
	registerLimitInt(KeyJobHealthMemoryServerPercent, "APP_JOB_HEALTH_MEMORY_SERVER_PERCENT", "50", "Job health: most server memory for one job", "A suggested job memory limit never passes this percent of its server's memory.", 5, 90)
	registerLimitInt(KeyJobHealthSlowerPercent, "APP_JOB_HEALTH_SLOWER_PERCENT", "50", "Job health: slower than before", "A job whose newer runs take this much longer, in percent, than its older runs is reported.", 10, 1000)
	registerLimitInt(KeyJobHealthSlowerMinSeconds, "APP_JOB_HEALTH_SLOWER_MIN_SECONDS", "30", "Job health: smallest duration that matters", "Smaller slowdowns are ignored, and no running-long warning is suggested below this many seconds.", 1, 3600)
	registerLimitInt(KeyJobHealthKillForgetRuns, "APP_JOB_HEALTH_KILL_FORGET_RUNS", "10", "Job health: successes that clear a memory kill", "After this many later successful runs an earlier memory kill is no longer reported.", 1, 200)
	registerLimitInt(KeyJobHealthMinOverlaps, "APP_JOB_HEALTH_MIN_OVERLAPS", "2", "Job health: overlaps before a finding", "Fewest scheduled runs that started while the previous one was still running before it is reported.", 1, 100)
	registerLimitInt(KeyJobHealthListMax, "APP_JOB_HEALTH_LIST_MAX", "200", "Job health: most jobs in one list", "Most jobs one job health request judges; the answer says when the list was cut.", 1, 5000)
	registerLimitInt(KeyJobHealthRunConfirmMillis, "APP_JOB_HEALTH_RUN_CONFIRM_MILLIS", "500", "Job health: wait to confirm a started run", "How long Apply and run now watches the new run for an immediate skip, in milliseconds.", 0, 10000)
	registerLimitInt(KeyJobHealthAttentionCache, "APP_JOB_HEALTH_ATTENTION_CACHE_SECONDS", "60", "Job health: attention reason cache", "How long the reason shown on a failing job in Needs attention is reused, in seconds. 0 turns it off.", 0, 3600)
}
