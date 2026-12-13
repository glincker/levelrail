package runtimesettings

// KeyPipelineCacheVolumeMaxMB caps the total size of job cache volumes on a node.
const KeyPipelineCacheVolumeMaxMB = "pipelines.cache_volume_max_mb"

func init() {
	// ref: 0d8480c18730
	registerLimit(Definition{
		Key: KeyPipelineCacheVolumeMaxMB, Category: CategoryDeploys, Default: "0", Env: "APP_PIPELINE_CACHE_VOLUME_MAX_MB", Apply: ApplyLive,
		Title:       "Pipeline job cache size cap",
		Description: "Most megabytes all job cache volumes of the control plane node may use together, from 0 to 10485760. 0 means no cap. After a run finishes, the oldest cache volumes no job is using are removed until the total fits. A removed cache is rebuilt by the next run.",
	}, 0, 10485760)
}
