package runtimesettings

import "time"

// KeyDomainsReleaseHold is read by the store directly, so it must match store.DomainReleaseHoldKey.
const KeyDomainsReleaseHold = "domains.release_hold"

func init() {
	Register(Definition{
		Key: KeyDomainsReleaseHold, Category: CategorySecurity, Kind: KindDuration, Default: "24h", Apply: ApplyLive,
		Risk: RiskWeakensSecurity, CheckValue: durationRangeCheck(0, 30*24*time.Hour),
		Title:       "Domains: hold released names",
		Description: "How long an app domain that a team removed stays reserved for that team before an app of another team may claim it, from 0 to 720h. 0 turns the hold off. Domains claimed before this setting existed are not held until their app is saved again.",
	})
}
