package runtimesettings

// KeyLinkingEnabled lets this server link to other servers.
const KeyLinkingEnabled = "linking.enabled"

func init() {
	// ref: 373d1ab4e9b3
	Register(Definition{
		Key: KeyLinkingEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "LEVELRAIL_CORE_LINK_MODE", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true, FailClosed: true,
		Title:       "Link to other servers",
		Description: "Allows links between this server and other Levelrail servers. Off unless you turn it on. When on, a separate restricted process runs only while a link or an open invitation exists. Turning it off closes every link connection within seconds. It needs the decision engine on a Linux server.",
	})
}
