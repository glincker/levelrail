package runtimesettings

// Syslog receiver keys.
const (
	KeySyslogEnabled   = "syslog.enabled"
	KeySyslogListen    = "syslog.listen"
	KeySyslogSources   = "syslog.allowed_sources"
	KeySyslogPerSecond = "syslog.max_lines_per_second"
)

func init() {
	// ref: b1d572898404
	add := func(d Definition) {
		d.Category, d.Apply = CategoryNetworking, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeySyslogEnabled, Kind: KindBool, Default: "false", Env: "APP_SYSLOG_ENABLED",
		Title: "Receive syslog", Description: "Listen for syslog from routers and other LAN devices over UDP and TCP."})
	add(Definition{Key: KeySyslogListen, Kind: KindString, Default: ":5514", Env: "APP_SYSLOG_LISTEN",
		Title: "Syslog listen address", Description: "Address and port. Open the port in the host firewall for LAN devices only."})
	add(Definition{Key: KeySyslogSources, Kind: KindString, Default: "", Env: "APP_SYSLOG_ALLOWED_SOURCES",
		Title: "Syslog allowed sources", Description: "Comma separated addresses or CIDR blocks. Empty accepts nothing."})
	add(Definition{Key: KeySyslogPerSecond, Kind: KindInt, Default: "200", Env: "APP_SYSLOG_MAX_LINES_PER_SECOND", CheckValue: intRangeCheck(1, 100000),
		Title: "Syslog rate limit", Description: "Lines accepted per second across all devices; the rest are dropped and counted."})
}
