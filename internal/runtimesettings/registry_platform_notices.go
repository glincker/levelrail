package runtimesettings

import "time"

// Keys of the opt in platform notices: server back after an outage, and new release.
const (
	KeyOutageNotifyChannels  = "outage.notify_channels"
	KeyOutageNotifySettle    = "outage.notify_settle"
	KeyReleaseNotifyChannels = "updates.release_notify_channels"
)

func init() {
	// ref: 39555de3d67f
	add := func(d Definition) {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeyOutageNotifyChannels, Kind: KindString, Default: "", Env: "APP_OUTAGE_NOTIFY_CHANNELS",
		Title: "Reboot and restart notice channels", Description: "Comma separated ids of server wide notification channels told after a server reboot or control plane restart. Empty sends nothing."})
	add(Definition{Key: KeyOutageNotifySettle, Kind: KindDuration, Default: "5m", Env: "APP_OUTAGE_NOTIFY_SETTLE", CheckValue: durationRangeCheck(time.Minute, time.Hour),
		Title: "Reboot and restart notice delay", Description: "How long apps get to come back before the notice lists the ones that did not."})
	add(Definition{Key: KeyReleaseNotifyChannels, Kind: KindString, Default: "", Env: "APP_UPDATES_RELEASE_NOTIFY_CHANNELS",
		Title: "New release notice channels", Description: "Comma separated ids of server wide notification channels told once about each new release. Setting it also turns the periodic release check on. Empty sends nothing."})
}
