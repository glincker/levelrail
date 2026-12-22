package runtimesettings

import "time"

// KeyAlertsMeshLinkHold is how long a private link must stay down before the alert fires.
const KeyAlertsMeshLinkHold = "alerts.mesh_link_hold"

func init() {
	// ref: a02e0a64c0a0
	Register(Definition{
		Key: KeyAlertsMeshLinkHold, Category: CategoryObservability, Kind: KindDuration, Default: "5m",
		Env: "APP_ALERTS_MESH_LINK_HOLD", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(0, 24*time.Hour),
		Title:       "Private link alert hold time",
		Description: "How long the private link between two servers must stay down before the mesh_link_down alert fires, from 0s to 24h. A rule with its own for duration uses that instead.",
	})
}
