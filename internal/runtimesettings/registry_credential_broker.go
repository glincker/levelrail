package runtimesettings

// Settings of the per-app credential broker sidecar.
const (
	KeyEgressBrokerImage = "egress.broker_image"
	KeyEgressBrokerPort  = "egress.broker_port"
	// KeyEgressBrokerMemoryMiB is sized for the exec that maps the whole proxy binary.
	KeyEgressBrokerMemoryMiB = "egress.broker_memory_mib"
)

func init() {
	// ref: 1bb3238c2e16
	Register(Definition{
		Key: KeyEgressBrokerImage, Category: CategorySecurity, Kind: KindString, Default: "",
		Env: "LEVELRAIL_EGRESS_BROKER_IMAGE", Apply: ApplyLive,
		Title:       "Credential broker image",
		Description: "Image that runs an app's credential broker sidecar. Empty uses the image of this release. A development build must set it.",
	})
	Register(Definition{
		Key: KeyEgressBrokerPort, Category: CategorySecurity, Kind: KindInt, Default: "18400",
		Env: "LEVELRAIL_EGRESS_BROKER_PORT", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1024, 65000),
		Title:       "Credential broker port",
		Description: "Loopback port the credential broker listens on inside each app's network namespace. Change it if an app already uses 18400.",
	})
	Register(Definition{
		Key: KeyEgressBrokerMemoryMiB, Category: CategorySecurity, Kind: KindInt, Default: "384",
		Env: "LEVELRAIL_EGRESS_BROKER_MEMORY_MIB", Apply: ApplyLive,
		CheckValue:  intRangeCheck(128, 4096),
		Title:       "Credential broker memory",
		Description: "Memory limit in MiB for each app's credential broker sidecar. Delivering credentials runs the proxy binary once more, so values below 256 can get it killed.",
	})
}
