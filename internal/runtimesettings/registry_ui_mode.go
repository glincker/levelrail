package runtimesettings

// KeyUIMode is the instance-wide preset chosen on first run; empty means not chosen yet.
const KeyUIMode = "ui.mode"

func init() {
	Register(Definition{
		Key: KeyUIMode, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_UI_MODE", Apply: ApplyLive,
		CheckValue:  oneOfCheck("", "laptop", "homelab", "vps-single", "vps-multi", "team-k8s", "iac"),
		Title:       "Mode: where Levelrail runs",
		Description: "A preset for default navigation, dashboard and first-run steps: laptop, homelab, vps-single, vps-multi, team-k8s or iac. Empty means not chosen. A mode only fills defaults and never locks a setting.",
	})
}
