package runtimesettings

// KeyNodeWakePort is the UDP port a magic packet is sent to.
const KeyNodeWakePort = "nodes.wake_udp_port"

func init() {
	// ref: a4a0f74c9e81
	registerLimit(Definition{
		Key: KeyNodeWakePort, Category: CategoryObservability, Default: "9", Env: "LEVELRAIL_NODE_WAKE_UDP_PORT", Apply: ApplyLive,
		Title:       "Wake on LAN port",
		Description: "UDP port the wake packet is sent to. Most machines listen on 9, some on 7. From 1 to 65535. The next wake uses a changed value.",
	}, 1, 65535)
}
