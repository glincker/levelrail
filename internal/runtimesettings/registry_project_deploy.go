package runtimesettings

// Keys for the ordered project deploy and rollback.
const (
	KeyProjectDeployHealthTimeout = "projects.deploy.health_timeout_seconds"
	KeyProjectDeployHealthPoll    = "projects.deploy.health_poll_seconds"
)

func init() {
	// ref: f15c8d67a9b6
	for _, d := range []Definition{
		{Key: KeyProjectDeployHealthTimeout, Category: CategoryDeploys, Kind: KindInt, Default: "120", Env: "APP_PROJECT_DEPLOY_HEALTH_TIMEOUT_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(5, 3600), Title: "Project deploy health wait (seconds)", Description: "How long an ordered project deploy or rollback waits for one service to turn healthy before it stops and rolls back. From 5 to 3600."},
		{Key: KeyProjectDeployHealthPoll, Category: CategoryDeploys, Kind: KindInt, Default: "2", Env: "APP_PROJECT_DEPLOY_HEALTH_POLL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 60), Title: "Project deploy health check interval (seconds)", Description: "How often an ordered project deploy rechecks a service while waiting for it. From 1 to 60."},
	} {
		Register(d)
	}
}
