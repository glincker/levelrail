package runtimesettings

// KeyDeploySystemEnv turns the LEVELRAIL_* variables of new app containers on or off.
const KeyDeploySystemEnv = "deploy.system_env"

func init() {
	// ref: afc1b7df1396
	Register(Definition{
		Key: KeyDeploySystemEnv, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_DEPLOY_SYSTEM_ENV", Apply: ApplyLive,
		Title:       "Tell apps their commit, deploy and address",
		Description: "Sets LEVELRAIL_GIT_COMMIT, LEVELRAIL_GIT_BRANCH, LEVELRAIL_DEPLOY_ID, LEVELRAIL_APP_URL and LEVELRAIL_ENVIRONMENT in every new app container. A value Levelrail does not know is left unset, and a variable you set on the app keeps its value. Running containers are not touched: a change applies with the next deploy.",
	})
}
