package runtimesettings

// KeyPluginsEgressMode picks how declared plugin outbound hosts are enforced.
const KeyPluginsEgressMode = "plugins.egress_mode"

func init() {
	// ref: 7b120436b9f8
	Register(Definition{
		Key: KeyPluginsEgressMode, Category: CategorySecurity, Kind: KindString, Default: "proxy",
		Env: "APP_PLUGIN_EGRESS_MODE", Apply: ApplyLive, Risk: RiskWeakensSecurity, AllowedStrings: []string{"proxy", "open"},
		Title:       "Plugin outbound hosts",
		Description: "proxy enforces each plugin's declared outbound hosts through an allowlisting sidecar and gives plugins a network with no route out. open lets plugins that declare hosts reach the whole internet. If the sidecar image cannot run, plugins that need the network stay down and say why. Only an explicit open (here or in APP_PLUGIN_EGRESS_MODE) turns enforcement off.",
	})
}
