package runtimesettings

// KeyApprovalsRiskyProjects lists the project ids that need a second admin for risky actions.
const KeyApprovalsRiskyProjects = "approvals.risky_projects"

func init() {
	// ref: 7c1d52e90b3a
	Register(Definition{
		Key: KeyApprovalsRiskyProjects, Category: CategoryDeploys, Kind: KindStringList, Default: "", Env: "APP_APPROVALS_RISKY_PROJECTS", Apply: ApplyLive, FailClosed: true,
		Title:       "Second admin for risky actions",
		Description: "Project ids where deploys to production, app deletes and restores wait for a second admin to approve. Empty means off. A changed list applies to the next request.",
	})
}
