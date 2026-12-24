package runtimesettings

import "time"

// Local DNS server (Pi-hole, AdGuard Home, Technitium) settings. The connection and its credential are not here.
const (
	KeyLANDNSAllowPrivate      = "networking.lan_dns_allow_private"
	KeyLANDNSSyncInterval      = "networking.lan_dns_sync_interval"
	KeyLANDNSMaxBackoff        = "networking.lan_dns_max_backoff"
	KeyLANDNSRequestsPerMinute = "networking.lan_dns_requests_per_minute"
)

func init() {
	// ref: 15bb39630c6f
	Register(Definition{
		Key: KeyLANDNSAllowPrivate, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_LAN_DNS_ALLOW_PRIVATE_NETWORKS", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Local DNS server on a private network",
		Description: "Lets the local DNS connection reach a Pi-hole, AdGuard Home or Technitium server on a private or loopback address. Metadata and link-local addresses stay refused. The next connection uses a changed value.",
	})
	Register(Definition{
		Key: KeyLANDNSSyncInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "1m",
		Env: "APP_LAN_DNS_SYNC_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(15*time.Second, 24*time.Hour),
		Title:       "Local DNS sync interval",
		Description: "How often app names are compared with the connected local DNS server, from 15s to 24h.",
	})
	Register(Definition{
		Key: KeyLANDNSMaxBackoff, Category: CategoryNetworking, Kind: KindDuration, Default: "30m",
		Env: "APP_LAN_DNS_MAX_BACKOFF", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Local DNS longest retry wait",
		Description: "The wait doubles after each failed sync up to this, so a wrong password does not lock the DNS server. From 1m to 24h.",
	})
	registerLimit(Definition{
		Key: KeyLANDNSRequestsPerMinute, Category: CategoryNetworking, Default: "12",
		Env: "APP_LAN_DNS_REQUESTS_PER_MINUTE", Apply: ApplyLive,
		Title:       "Local DNS requests per minute",
		Description: "How many connect, sync and disconnect requests may contact the local DNS server each minute, from 1 to 600. Scheduled syncs do not count.",
	}, 1, 600)
}
