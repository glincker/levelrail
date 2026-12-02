package runtimesettings

// KeyPasskeyRequiredRoles lists the curated role names held at passkey enrollment until they have one.
const KeyPasskeyRequiredRoles = "security.passkey_required_roles"

func init() {
	Register(Definition{
		Key: KeyPasskeyRequiredRoles, Category: CategorySecurity, Kind: KindStringList, Default: "",
		Env: "APP_PASSKEY_REQUIRED_ROLES", Apply: ApplyLive,
		Title:       "Roles that must use a passkey",
		Description: "Role names (admin, operator, viewer) whose users, without a registered passkey, can only reach passkey enrollment and sign-out. Empty turns the rule off. Roots are covered by the separate root passkey rule. SAML sign-ins are exempt.",
	})
}
