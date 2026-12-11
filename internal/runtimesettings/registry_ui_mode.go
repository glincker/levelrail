package runtimesettings

import "github.com/glincker/levelrail/internal/usagemode"

// KeyUIMode is the instance-wide preset chosen on first run; empty means not chosen yet.
const KeyUIMode = "ui.mode"

func init() {
	Register(Definition{
		Key: KeyUIMode, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_UI_MODE", Apply: ApplyLive,
		CheckValue:  oneOfCheck(append([]string{""}, usagemode.Accepted()...)...),
		Title:       "Usage mode",
		Description: "Usage mode: server, home, hybrid or computer. It only changes what is listed first in the sidebar, dashboard, settings, templates and setup guide. Nothing is removed and no setting is locked. Empty means not chosen and behaves like hybrid. Values stored by older releases (laptop, homelab, vps-single, vps-multi, team-k8s, iac) stay accepted.",
	})
}
