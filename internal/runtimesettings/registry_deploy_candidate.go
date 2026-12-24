package runtimesettings

// Limits of deploy candidates (apps candidate, POST /api/v1/apps/{name}/candidate).
const (
	KeyDeployCandidateDefaultTTLSeconds = "deploy_candidate.default_ttl_seconds"
	KeyDeployCandidateMaxTTLSeconds     = "deploy_candidate.max_ttl_seconds"
	KeyDeployCandidateSweepIntervalSecs = "deploy_candidate.sweep_interval_seconds"
)

func init() {
	Register(Definition{
		Key: KeyDeployCandidateDefaultTTLSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "14400",
		Env: "APP_DEPLOY_CANDIDATE_DEFAULT_TTL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(300, 2592000),
		Title:       "Deploy candidates: default lifetime",
		Description: "How long in seconds a version tried on a private address stays up when the request names no time. Capped by the maximum lifetime.",
	})
	Register(Definition{
		Key: KeyDeployCandidateMaxTTLSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "604800",
		Env: "APP_DEPLOY_CANDIDATE_MAX_TTL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(300, 2592000),
		Title:       "Deploy candidates: maximum lifetime",
		Description: "The longest a version tried on a private address may stay up, in seconds. A longer request is lowered to this value.",
	})
	Register(Definition{
		Key: KeyDeployCandidateSweepIntervalSecs, Category: CategoryDeploys, Kind: KindInt, Default: "30",
		Env: "APP_DEPLOY_CANDIDATE_SWEEP_INTERVAL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(5, 3600),
		Title:       "Deploy candidates: cleanup interval",
		Description: "How often in seconds expired, discarded and already live candidates are removed.",
	})
}
