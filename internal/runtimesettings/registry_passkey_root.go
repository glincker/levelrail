package runtimesettings

// KeyRequirePasskeyForRoot holds root-level accounts at passkey enrollment until they have one.
const KeyRequirePasskeyForRoot = "security.require_passkey_for_root"

func init() {
	Register(Definition{
		Key: KeyRequirePasskeyForRoot, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_REQUIRE_PASSKEY_FOR_ROOT", Apply: ApplyLive,
		Title:       "Require a passkey for root accounts",
		Description: "When on, a root-level account without a registered passkey can only reach passkey enrollment and sign-out (passkey_enrollment_required). An authenticator app alone no longer counts for root. Turning it on is refused while any root account has no passkey. SAML sign-ins are exempt.",
	})
}
