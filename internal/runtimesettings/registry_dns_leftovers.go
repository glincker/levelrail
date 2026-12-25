package runtimesettings

// Bounds for the leftover DNS record check and its delete.
const (
	KeyDNSLeftoversMaxZones  = "dns.leftovers_max_zones"
	KeyDNSLeftoversDeleteMax = "dns.leftovers_delete_max"
	KeyDNSLeftoversCacheSecs = "dns.leftovers_cache_seconds"
)

func init() {
	// ref: 6dcad40befd0
	Register(Definition{
		Key: KeyDNSLeftoversMaxZones, Category: CategoryNetworking, Kind: KindInt, Default: "100", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 1000),
		Title:       "Zones read by the leftover record check",
		Description: "The leftover DNS record check reads every zone to find records that point into the checked zone. With more zones than this it answers with an error instead of guessing. From 1 to 1000.",
	})
	Register(Definition{
		Key: KeyDNSLeftoversDeleteMax, Category: CategoryNetworking, Kind: KindInt, Default: "20", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 20),
		Title:       "Leftover records deleted per request",
		Description: "How many leftover DNS records one delete request may remove, one after the other. From 1 to 20.",
	})
	Register(Definition{
		Key: KeyDNSLeftoversCacheSecs, Category: CategoryNetworking, Kind: KindInt, Default: "60", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 3600),
		Title:       "Leftover record check cache",
		Description: "Seconds the check reuses what it read from other zones, to stay within provider rate limits. A delete never uses it. From 0 to 3600.",
	})
}
