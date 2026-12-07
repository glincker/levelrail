package runtimesettings

// KeySessionsBinding is how a session reacts when its browser family or network changes after sign-in.
const KeySessionsBinding = "sessions.binding"

func init() {
	// ref: b5ea81764532
	Register(Definition{
		Key: KeySessionsBinding, Category: CategorySecurity, Kind: KindString, Default: "off",
		Env: "APP_SESSIONS_BINDING", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		AllowedStrings: []string{"off", "warn", "require"},
		StrengthOrder:  []string{"off", "warn", "require"},
		CheckValue:     oneOfCheck("off", "warn", "require"),
		Title:          "Session binding",
		Description:    "Compares each request with the browser family and network (IPv4 /24, IPv6 /48) a session signed in from. off ignores changes, warn records one security event per change and shows it in Sessions and devices, require ends the session with session_rebind_required so the person signs in again. Keep off for people on mobile networks; require suits fixed-location admins. The next request uses a changed value.",
	})
}
