package runtimesettings

// KeyDeployRemoveAnonymousVolumes controls volume cleanup when a container is replaced or removed.
const KeyDeployRemoveAnonymousVolumes = "deploy.remove_anonymous_volumes"

// KeyDeployStopFirstDefault sets whether a single replica with a writable volume stops before its replacement starts.
const KeyDeployStopFirstDefault = "deploy.stop_first_default"

func init() {
	Register(Definition{
		Key: KeyDeployStopFirstDefault, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_DEPLOY_STOP_FIRST_DEFAULT", Apply: ApplyLive,
		Title:       "Stop first on single-writer volumes",
		Description: "When on, a deploy of one replica with a writable volume or bind mount stops the old release before the new one starts, so two writers never share the data. Turn off to overlap by default and avoid the short downtime. An app's own volume_overlap or x-levelrail-volume-overlap choice always wins.",
	})
	Register(Definition{
		Key: KeyDeployRemoveAnonymousVolumes, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_DEPLOY_REMOVE_ANONYMOUS_VOLUMES", Apply: ApplyLive,
		Title:       "Remove anonymous volumes with replaced containers",
		Description: "When a container is replaced by a redeploy or removed with its app, also delete the unnamed volumes Docker created for the image's VOLUME lines (docker rm -v). Named volumes, including every volume you attach to an app, are never removed. Turn off to keep them.",
	})
}
