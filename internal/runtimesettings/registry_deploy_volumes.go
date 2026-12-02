package runtimesettings

// KeyDeployRemoveAnonymousVolumes controls volume cleanup when a container is replaced or removed.
const KeyDeployRemoveAnonymousVolumes = "deploy.remove_anonymous_volumes"

func init() {
	Register(Definition{
		Key: KeyDeployRemoveAnonymousVolumes, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_DEPLOY_REMOVE_ANONYMOUS_VOLUMES", Apply: ApplyLive,
		Title:       "Remove anonymous volumes with replaced containers",
		Description: "When a container is replaced by a redeploy or removed with its app, also delete the unnamed volumes Docker created for the image's VOLUME lines (docker rm -v). Named volumes, including every volume you attach to an app, are never removed. Turn off to keep them.",
	})
}
