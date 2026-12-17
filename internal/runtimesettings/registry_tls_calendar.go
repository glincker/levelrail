package runtimesettings

// Certificate expiry calendar feed and weekly digest.
const (
	KeyTLSCalendarAlarmDays  = "tls.calendar.alarm_days"
	KeyTLSCalendarRatePerMin = "tls.calendar.rate_per_minute"
	KeyTLSDigestEnabled      = "tls.digest.enabled"
	KeyTLSDigestWeekday      = "tls.digest.weekday"
	KeyTLSDigestHour         = "tls.digest.hour"
	KeyTLSDigestDaysAhead    = "tls.digest.days_ahead"
	KeyTLSDigestChannelIDs   = "tls.digest.channel_ids"
)

func init() {
	// ref: 0d7c0f7ae5fc
	// ref: 5f2c8a91d3e4
	Register(Definition{
		Key: KeyTLSCalendarAlarmDays, Category: CategoryNetworking, Kind: KindStringList, Default: "14:3", Apply: ApplyLive,
		CheckItem:   intRangeCheck(0, 365),
		Title:       "Certificate calendar reminders",
		Description: "Days before expiry that each calendar event reminds you. Whole numbers from 0 to 365.",
	})
	Register(Definition{
		Key: KeyTLSCalendarRatePerMin, Category: CategoryNetworking, Kind: KindInt, Default: "30", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 600),
		Title:       "Certificate calendar requests per minute",
		Description: "Feed requests one client address may make a minute. From 1 to 600.",
	})
	Register(Definition{
		Key: KeyTLSDigestEnabled, Category: CategoryNetworking, Kind: KindBool, Default: "false", Apply: ApplyLive,
		Title:       "Weekly certificate digest",
		Description: "Send a weekly summary of expiring, renewed and failing certificates to the chosen notification channels.",
	})
	Register(Definition{
		Key: KeyTLSDigestWeekday, Category: CategoryNetworking, Kind: KindInt, Default: "1", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 6),
		Title:       "Certificate digest weekday",
		Description: "Day the digest is sent, 0 is Sunday and 6 is Saturday, in the server's time zone.",
	})
	Register(Definition{
		Key: KeyTLSDigestHour, Category: CategoryNetworking, Kind: KindInt, Default: "8", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 23),
		Title:       "Certificate digest hour",
		Description: "Hour of day the digest is sent. From 0 to 23.",
	})
	Register(Definition{
		Key: KeyTLSDigestDaysAhead, Category: CategoryNetworking, Kind: KindInt, Default: "30", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 365),
		Title:       "Certificate digest look ahead",
		Description: "Days ahead the digest lists expiring certificates. From 1 to 365.",
	})
	Register(Definition{
		Key: KeyTLSDigestChannelIDs, Category: CategoryNetworking, Kind: KindStringList, Default: "", Apply: ApplyLive,
		Title:       "Certificate digest channels",
		Description: "Notification channel ids that receive the digest.",
	})
}
