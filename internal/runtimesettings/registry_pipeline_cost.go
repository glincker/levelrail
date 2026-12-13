package runtimesettings

// KeyPipelineCostRate prices pipeline runs for the cost estimate; 0 hides cost everywhere.
const KeyPipelineCostRate = "pipelines.cost_per_compute_minute_micros"

// PipelineCostRateCeil keeps the product of rate and minutes far below int64.
const PipelineCostRateCeil = 1_000_000_000

func init() {
	// ref: 097db3d6220d
	Register(Definition{
		Key: KeyPipelineCostRate, Category: CategoryDeploys, Kind: KindInt, Default: "0", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, PipelineCostRateCeil),
		Title:       "Pipeline cost per compute minute",
		Description: "Price of one compute minute of a pipeline job, in millionths of your currency (2000 is 0.002). Runs and insights show an estimate of duration times this rate. 0 turns the estimate off. Applies to the next view.",
	})
}
