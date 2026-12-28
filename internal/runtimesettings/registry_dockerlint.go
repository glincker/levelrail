package runtimesettings

// KeyLintMinReleaseAgeDays opts in to the Dockerfile release age hint.
const KeyLintMinReleaseAgeDays = "builds.lint_min_release_age_days"

func init() {
	// ref: 67ea622b2bb7
	registerLimit(Definition{
		Key: KeyLintMinReleaseAgeDays, Category: CategoryDeploys, Default: "0", Env: "LEVELRAIL_LINT_MIN_RELEASE_AGE_DAYS", Apply: ApplyLive,
		Title:       "Dockerfile check: minimum package age",
		Description: "Warn when a build may install a package published fewer days ago than this, from 0 to 365. 0 turns the hint off.",
	}, 0, 365)
}
