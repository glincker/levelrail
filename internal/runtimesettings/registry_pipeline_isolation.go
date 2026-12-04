package runtimesettings

// Settings for pipeline runs of code the instance does not trust.
const (
	KeyPipelineForkControlPlane = "pipelines.fork_runs_on_control_plane"
	KeyPipelineRestrictedPids   = "pipelines.restricted_pids_limit"

	PipelineRestrictedPidsFloor = 64
	PipelineRestrictedPidsCeil  = 32768
)

func init() {
	// ref: 95928be9b6f8
	Register(Definition{
		Key: KeyPipelineForkControlPlane, Category: CategoryDeploys, Kind: KindBool, Default: "false",
		Env: "APP_PIPELINE_FORK_RUNS_ON_CONTROL_PLANE", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Fork pull request runs on the control plane",
		Description: "Lets pipeline runs of pull requests from forks run on the control plane host. Off by default: such a job fails unless a build node can take it. Applies to the next job.",
	})
	registerLimit(Definition{
		Key: KeyPipelineRestrictedPids, Category: CategoryDeploys, Default: "1024", Env: "APP_PIPELINE_RESTRICTED_PIDS_LIMIT", Apply: ApplyLive,
		Title:       "Untrusted pipeline jobs: process limit",
		Description: "Most processes in the job container of an untrusted pipeline run, from 64 to 32768. Applies to the next job.",
	}, PipelineRestrictedPidsFloor, PipelineRestrictedPidsCeil)
}
