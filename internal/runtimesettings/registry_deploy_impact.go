package runtimesettings

import "time"

// Settings for the before and after comparison shown on one deploy.
const (
	KeyDeployImpactWindow                = "deploy_impact.window"
	KeyDeployImpactResourceRatioPercent  = "deploy_impact.resource_ratio_percent"
	KeyDeployImpactMinCPUPointIncrease   = "deploy_impact.min_cpu_point_increase"
	KeyDeployImpactMinMemoryIncreaseMiBs = "deploy_impact.min_memory_increase_mib"
)

func init() {
	// ref: d6d9c53b14a7
	for _, d := range []Definition{
		{Key: KeyDeployImpactWindow, Kind: KindDuration, Default: "15m", Env: "APP_DEPLOY_IMPACT_WINDOW",
			CheckValue: durationRangeCheck(time.Minute, 24*time.Hour), Title: "Deploy impact window",
			Description: "How long before and after a deploy are compared. It should be longer than bad_release.settle."},
		{Key: KeyDeployImpactResourceRatioPercent, Kind: KindInt, Default: "150", Env: "APP_DEPLOY_IMPACT_RESOURCE_RATIO_PERCENT",
			CheckValue: intRangeCheck(101, 10000), Title: "How much more CPU or memory counts",
			Description: "CPU or memory must reach this percent of its earlier average to count as worse. 150 means half as much again."},
		{Key: KeyDeployImpactMinCPUPointIncrease, Kind: KindInt, Default: "10", Env: "APP_DEPLOY_IMPACT_MIN_CPU_POINT_INCREASE",
			CheckValue: intRangeCheck(0, 10000), Title: "Smallest rise in CPU",
			Description: "Average CPU must rise by at least this many percentage points to count."},
		{Key: KeyDeployImpactMinMemoryIncreaseMiBs, Kind: KindInt, Default: "64", Env: "APP_DEPLOY_IMPACT_MIN_MEMORY_INCREASE_MIB",
			CheckValue: intRangeCheck(0, 1048576), Title: "Smallest rise in memory",
			Description: "Average memory must rise by at least this many MiB to count."},
	} {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
}
