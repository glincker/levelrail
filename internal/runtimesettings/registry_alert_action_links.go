package runtimesettings

import "time"

// Signed Roll back and Mute 1 hour links in failed deploy and alert chat messages.
const (
	KeyAlertsActionLinksEnabled = "alerts.action_links_enabled"
	KeyAlertsActionLinkTTL      = "alerts.action_link_ttl"
)

func init() {
	// ref: 8c28bc3a228b
	Register(Definition{
		Key: KeyAlertsActionLinksEnabled, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_ALERTS_ACTION_LINKS_ENABLED", Apply: ApplyLive,
		Title:       "Action links in alert messages",
		Description: "Adds signed Roll back and Mute 1 hour links to failed deploy and alert chat messages. Each opens a dashboard confirm page and needs a signed-in user with the right ability. Only chat channels get links. Needs an https dashboard address or an explicit dashboard URL.",
	})
	Register(Definition{
		Key: KeyAlertsActionLinkTTL, Category: CategoryObservability, Kind: KindDuration, Default: "30m",
		Env: "APP_ALERTS_ACTION_LINK_TTL", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(5*time.Minute, 24*time.Hour),
		Title:       "Action link lifetime",
		Description: "How long a Roll back or Mute link stays valid, from 5m to 24h. Each link works once; used links are remembered in memory, so after a restart this lifetime alone limits replay.",
	})
}
