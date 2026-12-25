package runtimesettings

// KeyDBPasswordCommandTimeoutSeconds bounds one command of a password rotation.
const KeyDBPasswordCommandTimeoutSeconds = "databases.password_command_timeout_seconds"

func init() {
	// ref: 3039a8416f1a
	registerLimit(Definition{
		Key: KeyDBPasswordCommandTimeoutSeconds, Category: CategorySecurity, Default: "60",
		Env: "APP_DATABASES_PASSWORD_COMMAND_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Password rotation: command timeout (seconds)",
		Description: "Longest one command of a password rotation may run in the database. A rotation that runs out of time is settled on the next pass. From 5 to 600.",
	}, 5, 600)
}
