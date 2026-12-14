package runtimesettings

// KeyImageSignatureMode is the instance default for per-project image signature checks at deploy.
const KeyImageSignatureMode = "security.image_signature_mode"

func init() {
	// ref: 239a615e3a10
	Register(Definition{
		Key: KeyImageSignatureMode, Category: CategorySecurity, Kind: KindString, Default: "off",
		Env: "APP_IMAGE_SIGNATURE_MODE", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		StrengthOrder: []string{"off", "warn", "enforce"},
		CheckValue:    oneOfCheck("off", "warn", "enforce"),
		Title:         "Image signature check at deploy",
		Description:   "Default for projects without their own image signing policy. off skips the check, warn records the result as an app event and an audit row and deploys anyway, enforce stops a deploy whose image has no valid key based signature.",
	})
}
