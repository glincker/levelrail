package runtimesettings

import "time"

// KeyPipelineStreamPoll is how often a pipeline run stream re-reads the store.
const KeyPipelineStreamPoll = "pipelines.stream_poll"

// Bounds and default of KeyPipelineStreamPoll.
const (
	PipelineStreamPollFloor   = 100 * time.Millisecond
	PipelineStreamPollCeil    = 30 * time.Second
	PipelineStreamPollDefault = 500 * time.Millisecond
)

// KeyPipelinePlacementSharedSlots makes pipeline jobs count against the build node slots.
const KeyPipelinePlacementSharedSlots = "pipelines.placement.shared_slots"

// KeyPipelineFinallyTimeout is the most a job's finally block may take.
const KeyPipelineFinallyTimeout = "pipelines.finally_timeout"

// Bounds and default of KeyPipelineFinallyTimeout.
const (
	PipelineFinallyTimeoutFloor   = time.Second
	PipelineFinallyTimeoutCeil    = time.Hour
	PipelineFinallyTimeoutDefault = 10 * time.Minute
)

// KeyPipelineAlertCooldown spaces the runs one alert rule may start.
const KeyPipelineAlertCooldown = "pipelines.alert_trigger_cooldown"

// KeyPipelineAlertTimeout bounds starting the pipelines of one fired alert.
const KeyPipelineAlertTimeout = "pipelines.alert_trigger_timeout"

// KeyPipelineNotifyMaxPerRun caps the channel messages one run may send.
const KeyPipelineNotifyMaxPerRun = "pipelines.notify_max_per_run"

// KeyPipelineMaxParallel caps the shards one job may declare with parallel.
const KeyPipelineMaxParallel = "pipelines.max_parallel"

// KeyPipelineMaxChainDepth caps how many pipelines may start one another in a row.
const KeyPipelineMaxChainDepth = "pipelines.max_chain_depth"

// KeyPipelineServiceHealthTimeout is the longest wait for one job service to become healthy.
const KeyPipelineServiceHealthTimeout = "pipelines.service_health_timeout"

// KeyPipelineServiceReapTimeout bounds one server's leftover service sweep.
const KeyPipelineServiceReapTimeout = "pipelines.service_reap_timeout"

// Caps on a job's service containers.
const (
	KeyPipelineServiceMaxPerJob = "pipelines.service_max_per_job"
	KeyPipelineServiceMemory    = "pipelines.service_memory_mib"
	KeyPipelineServiceMaxMemory = "pipelines.service_max_memory_mib"
	KeyPipelineServiceCPU       = "pipelines.service_cpu_millis"
	KeyPipelineServiceMaxCPU    = "pipelines.service_max_cpu_millis"
	KeyPipelineServicePids      = "pipelines.service_pids_limit"
)

func init() {
	limit := func(key, env, def, title, desc string, lo, hi int) {
		registerLimit(Definition{Key: key, Category: CategoryDeploys, Default: def, Env: env, Apply: ApplyLive, Title: title, Description: desc}, lo, hi)
	}
	limit(KeyPipelineMaxParallel, "APP_PIPELINE_MAX_PARALLEL", "16", "Pipeline jobs: most parallel shards",
		"Most shards one job may declare with parallel, from 1 to 256. A run asking for more fails. A change applies to the next run.", 1, 256)
	limit(KeyPipelineNotifyMaxPerRun, "", "20", "Pipeline notify: most messages per run",
		"Most messages one pipeline run may send to notification channels, from 1 to 1000. Further notify steps fail. A change applies to the next send.", 1, 1000)
	limit(KeyPipelineMaxChainDepth, "APP_PIPELINE_MAX_CHAIN_DEPTH", "5", "Pipeline triggers: longest chain",
		"Most pipelines that may start one another in a row through on.pipeline, from 1 to 50. A longer chain stops there, which also ends loops. A change applies to the next finished run.", 1, 50)
	limit(KeyPipelineServiceMaxPerJob, "APP_PIPELINE_SERVICE_MAX_PER_JOB", "5", "Pipeline services: most per job",
		"Most service containers one job may declare, from 1 to 20. A job with more fails. A change applies to the next job.", 1, 20)
	limit(KeyPipelineServiceMemory, "APP_PIPELINE_SERVICE_MEMORY_MIB", "1024", "Pipeline services: default memory",
		"Memory limit of each service container in MiB, from 64 to 262144, used when the job sets no resources.memory. Never above the maximum. A change applies to the next job.", 64, 262144)
	limit(KeyPipelineServiceMaxMemory, "APP_PIPELINE_SERVICE_MAX_MEMORY_MIB", "4096", "Pipeline services: most memory",
		"Most memory in MiB a job's resources.memory may give each service container, from 64 to 262144. A change applies to the next job.", 64, 262144)
	limit(KeyPipelineServiceCPU, "APP_PIPELINE_SERVICE_CPU_MILLIS", "1000", "Pipeline services: default CPU",
		"CPU limit of each service container in thousandths of a core, from 100 to 256000, used when the job sets no resources.cpu. Never above the maximum. A change applies to the next job.", 100, 256000)
	limit(KeyPipelineServiceMaxCPU, "APP_PIPELINE_SERVICE_MAX_CPU_MILLIS", "4000", "Pipeline services: most CPU",
		"Most CPU in thousandths of a core a job's resources.cpu may give each service container, from 100 to 256000. A change applies to the next job.", 100, 256000)
	limit(KeyPipelineServicePids, "APP_PIPELINE_SERVICE_PIDS_LIMIT", "1024", "Pipeline services: process limit",
		"Most processes in each service container, from 64 to 32768. A lower container hardening limit still wins. A change applies to the next job.", 64, 32768)
}

// Step cache bounds. The size ceiling matches the largest builder cache budget.
const (
	KeyPipelineStepCacheMaxBytes = "pipelines.step_cache.max_bytes"
	KeyPipelineStepCacheTTL      = "pipelines.step_cache.ttl"

	PipelineStepCacheMaxBytesFloor   = 1 << 20
	PipelineStepCacheMaxBytesCeiling = 10 << 30
	PipelineStepCacheTTLFloor        = time.Hour
	PipelineStepCacheTTLCeil         = 90 * 24 * time.Hour
	PipelineStepCacheTTLDefault      = 7 * 24 * time.Hour
)

func init() {
	registerLimit(Definition{
		Key: KeyPipelineStepCacheMaxBytes, Category: CategoryObservability, Default: "536870912", Env: "APP_PIPELINE_STEP_CACHE_MAX_BYTES", Apply: ApplyLive,
		Title:       "Pipeline step cache: size bound",
		Description: "Total bytes the pipeline step cache may hold across apps, from 1 MiB to 10 GiB. The oldest entries are evicted first, and a single entry larger than this is not saved. A change applies to the next save.",
	}, PipelineStepCacheMaxBytesFloor, PipelineStepCacheMaxBytesCeiling)
	Register(Definition{
		Key: KeyPipelineStepCacheTTL, Category: CategoryObservability, Kind: KindDuration, Default: PipelineStepCacheTTLDefault.String(), Env: "APP_PIPELINE_STEP_CACHE_TTL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(PipelineStepCacheTTLFloor, PipelineStepCacheTTLCeil),
		Title:      "Pipeline step cache: age bound", Description: "How long an unused pipeline step cache entry is kept, from 1h to 2160h. Using an entry restarts its age. A change applies to the next lookup.",
	})
	Register(Definition{
		Key: KeyPipelinePlacementSharedSlots, Category: CategoryDeploys, Kind: KindBool, Default: "true", Env: "APP_PIPELINE_PLACEMENT_SHARED_SLOTS", Apply: ApplyLive,
		Title:       "Pipeline jobs share build node slots",
		Description: "When on, a pipeline job without a node counts against the same build slots as app builds on each node. Off gives pipeline jobs their own count per node, sized by the node slot limit. A change applies to the next job placement.",
	})
	Register(Definition{
		Key: KeyPipelineFinallyTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: PipelineFinallyTimeoutDefault.String(), Env: "APP_PIPELINE_FINALLY_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(PipelineFinallyTimeoutFloor, PipelineFinallyTimeoutCeil),
		Title:      "Pipeline finally block: longest run", Description: "The most a job's finally block may take, from 1s to 1h, and the limit used when a job sets no finally_timeout. A longer finally_timeout is cut to this. A change applies to the next finally block.",
	})
	Register(Definition{
		Key: KeyPipelineAlertCooldown, Category: CategoryDeploys, Kind: KindDuration, Default: "10m0s", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:      "Pipeline alert trigger: cooldown", Description: "Shortest gap between two runs one alert rule may start in one pipeline, from 1m to 24h. A change applies to the next firing alert.",
	})
	Register(Definition{
		Key: KeyPipelineAlertTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "30s", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 5*time.Minute),
		Title:      "Pipeline alert trigger: start timeout", Description: "Longest time starting the pipelines of one fired alert may take, from 1s to 5m. A change applies to the next firing alert.",
	})
	Register(Definition{
		Key: KeyPipelineServiceHealthTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "2m0s", Env: "APP_PIPELINE_SERVICE_HEALTH_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 30*time.Minute),
		Title:      "Pipeline services: longest health wait", Description: "How long a job waits for one service container to become healthy, from 1s to 30m. A shorter health.timeout in the pipeline file wins. A change applies to the next job.",
	})
	Register(Definition{
		Key: KeyPipelineServiceReapTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "30s", Env: "APP_PIPELINE_SERVICE_REAP_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title:      "Pipeline services: cleanup time per server", Description: "The longest one server may take to remove leftover service containers, from 1s to 10m. A change applies to the next cleanup.",
	})
	Register(Definition{
		Key: KeyPipelineStreamPoll, Category: CategoryObservability, Kind: KindDuration, Default: PipelineStreamPollDefault.String(), Env: "APP_PIPELINE_STREAM_POLL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(PipelineStreamPollFloor, PipelineStreamPollCeil),
		Title:      "Pipeline stream: poll interval", Description: "How often a pipeline run log stream checks for new lines and status changes, from 100ms to 30s. Applies to streams opened after the change.",
	})
}

// Hub row bounds. The page size is a setting so a large fleet can trade detail for speed.
const (
	KeyHubDefaultLimit = "hub.default_limit"
	KeyHubMaxLimit     = "hub.max_limit"

	HubLimitFloor = 1
	HubLimitCeil  = 500
)

func init() {
	registerLimit(Definition{
		Key: KeyHubDefaultLimit, Category: CategoryObservability, Default: "20", Env: "APP_HUB_DEFAULT_LIMIT", Apply: ApplyLive,
		Title:       "Hub: default rows",
		Description: "Rows the hub returns when a request gives no limit, from 1 to 500. A change applies to the next request.",
	}, HubLimitFloor, HubLimitCeil)
	registerLimit(Definition{
		Key: KeyHubMaxLimit, Category: CategoryObservability, Default: "100", Env: "APP_HUB_MAX_LIMIT", Apply: ApplyLive,
		Title:       "Hub: max rows",
		Description: "Most rows one hub request may return, from 1 to 500. Each row carries its stages, so a lower value is cheaper. A change applies to the next request.",
	}, HubLimitFloor, HubLimitCeil)
}
