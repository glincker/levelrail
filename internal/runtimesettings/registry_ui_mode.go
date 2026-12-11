package runtimesettings

import "slices"

// KeyUIMode is the instance-wide preset chosen on first run; empty means not chosen yet.
const KeyUIMode = "ui.mode"

func init() {
	// ref: f5903cbdb887
	Register(Definition{
		Key: KeyUIMode, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_UI_MODE", Apply: ApplyLive,
		CheckValue:  oneOfCheck(append([]string{""}, AcceptedUsageModes()...)...),
		Title:       "Usage mode",
		Description: "Usage mode: server, home, hybrid or computer. It only changes what is listed first in the sidebar, dashboard, settings, templates and setup guide. Nothing is removed and no setting is locked. Empty means not chosen and behaves like hybrid. Values stored by older releases (laptop, homelab, vps-single, vps-multi, team-k8s, iac) stay accepted.",
	})
}

// The usage modes a person or instance can pick.
const (
	ModeServer   = "server"
	ModeHome     = "home"
	ModeHybrid   = "hybrid"
	ModeComputer = "computer"
)

// UsageModes mirrors MODES in web/src/lib/usage/modes.ts.
var UsageModes = []string{ModeServer, ModeHome, ModeHybrid, ModeComputer}

// LegacyUsageModes mirrors LEGACY_MODES there: stored by older releases, still accepted, ranked like Hybrid.
var LegacyUsageModes = []string{"laptop", "homelab", "vps-single", "vps-multi", "team-k8s", "iac"}

// ValidUsageMode reports whether v may be stored.
func ValidUsageMode(v string) bool {
	// ref: 679b4aaed7fc
	return slices.Contains(UsageModes, v) || slices.Contains(LegacyUsageModes, v)
}

// AcceptedUsageModes lists every storable value, current ones first.
func AcceptedUsageModes() []string {
	return slices.Concat(UsageModes, LegacyUsageModes)
}

// NormalizeUsageMode maps any stored value, including empty and legacy ones, to a current mode.
func NormalizeUsageMode(v string) string {
	if slices.Contains(UsageModes, v) {
		return v
	}
	return ModeHybrid
}

// LocalOnlyMode reports whether the instance is only reachable from its own computer.
func LocalOnlyMode(v string) bool {
	return v == ModeComputer || v == "laptop"
}
