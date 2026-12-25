package runtimesettings

import "time"

// Registered keys for checking the addresses between apps.
const (
	KeyNetworkAddressCheckBudget = "network.address_check_budget"
	KeyNetworkAddressCheckTTL    = "network.address_check_ttl"
)

func init() {
	// ref: 34b3c028b2ab
	Register(Definition{
		Key: KeyNetworkAddressCheckBudget, Category: CategoryNetworking, Kind: KindDuration, Default: "30s",
		Env: "APP_NETWORK_ADDRESS_CHECK_BUDGET", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 5*time.Minute),
		Title:       "Address check: total time",
		Description: "How long one check of the addresses between apps may take in total, from 1s to 5m. Addresses not reached in time show as not checked. The next check uses a changed value.",
	})
	Register(Definition{
		Key: KeyNetworkAddressCheckTTL, Category: CategoryNetworking, Kind: KindDuration, Default: "5m",
		Env: "APP_NETWORK_ADDRESS_CHECK_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(30*time.Second, time.Hour),
		Title:       "Address check: how long a failure counts",
		Description: "How long a failed address check allows a fix that needs one, from 30s to 1h. After that the fix asks for a new check.",
	})
}
