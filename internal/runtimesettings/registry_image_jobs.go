package runtimesettings

// Limits for one-off jobs that run an image in a project without an app.
const (
	KeyImageJobsMaxConcurrent     = "image_jobs.max_concurrent_per_project"
	KeyImageJobsTimeoutSeconds    = "image_jobs.default_timeout_seconds"
	KeyImageJobsMaxTimeoutSeconds = "image_jobs.max_timeout_seconds"
	KeyImageJobsPullTimeout       = "image_jobs.pull_timeout_seconds"
	KeyImageJobsMemoryLimitMB     = "image_jobs.memory_limit_mb"
	KeyImageJobsMaxMemoryLimitMB  = "image_jobs.max_memory_limit_mb"
	KeyImageJobsCPULimitMillis    = "image_jobs.cpu_limit_millis"
	KeyImageJobsMaxCPULimitMillis = "image_jobs.max_cpu_limit_millis"
	KeyImageJobsHistoryKeep       = "image_jobs.history_keep"
)

func init() {
	// ref: 0816708fc912
	for _, s := range []struct {
		key, env, def, title, desc string
		min, max                   int
	}{
		{KeyImageJobsMaxConcurrent, "APP_IMAGE_JOBS_MAX_CONCURRENT_PER_PROJECT", "3", "Image jobs per project at once",
			"How many one-off image jobs may run in one project at the same time. A new job past the cap is refused with 429.", 1, 100},
		{KeyImageJobsTimeoutSeconds, "APP_IMAGE_JOBS_DEFAULT_TIMEOUT_SECONDS", "600", "Image job default timeout",
			"How long a one-off image job may run, in seconds, when the request sets no timeout.", 1, 86400},
		{KeyImageJobsMaxTimeoutSeconds, "APP_IMAGE_JOBS_MAX_TIMEOUT_SECONDS", "3600", "Image job timeout ceiling",
			"The longest a one-off image job may run, in seconds. A longer requested timeout is lowered to this value.", 1, 86400},
		{KeyImageJobsPullTimeout, "APP_IMAGE_JOBS_PULL_TIMEOUT_SECONDS", "900", "Image job pull timeout",
			"How long pulling the image of a one-off image job may take, in seconds. It does not count towards the job timeout.", 10, 7200},
		{KeyImageJobsMemoryLimitMB, "APP_IMAGE_JOBS_MEMORY_LIMIT_MB", "512", "Image job default memory",
			"Memory limit in MB of a one-off image job when neither the request nor the environment sets one.", 16, 1 << 20},
		{KeyImageJobsMaxMemoryLimitMB, "APP_IMAGE_JOBS_MAX_MEMORY_LIMIT_MB", "4096", "Image job memory ceiling",
			"The most memory in MB a one-off image job may ask for.", 16, 1 << 20},
		{KeyImageJobsCPULimitMillis, "APP_IMAGE_JOBS_CPU_LIMIT_MILLIS", "1000", "Image job default CPU",
			"CPU limit of a one-off image job in thousandths of a core (1000 is one core) when neither the request nor the environment sets one.", 10, 1 << 20},
		{KeyImageJobsMaxCPULimitMillis, "APP_IMAGE_JOBS_MAX_CPU_LIMIT_MILLIS", "4000", "Image job CPU ceiling",
			"The most CPU a one-off image job may ask for, in thousandths of a core.", 10, 1 << 20},
		{KeyImageJobsHistoryKeep, "APP_IMAGE_JOBS_HISTORY_KEEP", "50", "Image jobs kept per project",
			"How many one-off image jobs a project keeps in its history. Older finished jobs are removed when a new one starts.", 1, 500},
	} {
		Register(Definition{
			Key: s.key, Category: CategoryDeploys, Kind: KindInt, Default: s.def, Env: s.env, Apply: ApplyLive,
			CheckValue: intRangeCheck(s.min, s.max), Title: s.title, Description: s.desc,
		})
	}
}
