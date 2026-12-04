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

// KeyPipelineServiceHealthTimeout is the longest wait for one job service to become healthy.
const KeyPipelineServiceHealthTimeout = "pipelines.service_health_timeout"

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
		Key: KeyPipelineServiceHealthTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "2m0s", Env: "APP_PIPELINE_SERVICE_HEALTH_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 30*time.Minute),
		Title:      "Pipeline services: longest health wait", Description: "How long a job waits for one service container to become healthy, from 1s to 30m. A shorter health.timeout in the pipeline file wins. A change applies to the next job.",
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
