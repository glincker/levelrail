package runtimesettings

// KeyTLSExportKeyPerMinute caps private key exports per actor.
const KeyTLSExportKeyPerMinute = "tls.export.key_per_minute"

func init() {
	// ref: ef08f1465218
	Register(Definition{
		Key: KeyTLSExportKeyPerMinute, Category: CategoryNetworking, Kind: KindInt, Default: "5", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 600),
		Title:       "Certificate key exports per minute",
		Description: "Most private key exports one person or token may run per minute. From 1 to 600.",
	})
}
