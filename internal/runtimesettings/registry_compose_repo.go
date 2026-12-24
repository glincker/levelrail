package runtimesettings

import "time"

// Keys for compose apps deployed from a git repository.
const (
	KeyComposeRepoFileMaxBytes  = "compose.repo_file_max_bytes"
	KeyComposeRepoDeployTimeout = "compose.repo_deploy_timeout"
	KeyComposeRepoMaxBuilds     = "compose.repo_max_builds"
)

func init() {
	registerLimit(Definition{
		Key: KeyComposeRepoFileMaxBytes, Category: CategoryDeploys, Default: "524288", Env: "APP_COMPOSE_REPO_FILE_MAX_BYTES", Apply: ApplyLive,
		Title:       "Compose file size from git",
		Description: "Largest compose file a compose app deployed from a git repository may read from the checkout, in bytes. From 1024 to 4194304. A larger file fails the deploy.",
	}, 1024, 4194304)
	registerLimit(Definition{
		Key: KeyComposeRepoMaxBuilds, Category: CategoryDeploys, Default: "20", Env: "APP_COMPOSE_REPO_MAX_BUILDS", Apply: ApplyLive,
		Title:       "Compose builds from git",
		Description: "Most services with build: that one compose file deployed from a git repository may have, from 1 to 100. A file with more fails the deploy before anything is built.",
	}, 1, 100)
	Register(Definition{
		Key: KeyComposeRepoDeployTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "10m",
		Env: "APP_COMPOSE_REPO_DEPLOY_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(30*time.Second, 2*time.Hour),
		Title:       "Compose deploy from git timeout",
		Description: "How long one push deploy of a compose app from git may take to fetch the repository and apply the file, from 30s to 2h. It runs apart from the webhook request, so a forge timeout never stops it halfway.",
	})
}
