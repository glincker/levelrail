package runtimesettings

// KeyEnvContractMode is the deploy gate mode for the per-app env contract.
const KeyEnvContractMode = "env.contract.mode"

func init() {
	Register(Definition{
		Key: KeyEnvContractMode, Category: CategorySecurity, Kind: KindString, Default: "warn",
		Env: "APP_ENV_CONTRACT_MODE", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		StrengthOrder: []string{"off", "warn", "block"},
		CheckValue:    oneOfCheck("off", "warn", "block"),
		Title:         "Env contract at deploy",
		Description:   "What a deploy does when an app's required env keys are missing, empty or malformed. off skips the check, warn records an app event and deploys anyway, block stops the deploy before any container changes. Messages list key names and reasons, never values.",
	})
}
