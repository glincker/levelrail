package egress

// Environment variable names read by the proxy program.
const (
	EnvConnectTimeout = "APP_PLUGIN_EGRESS_CONNECT_TIMEOUT"
	EnvIdleTimeout    = "APP_PLUGIN_EGRESS_IDLE_TIMEOUT"
	EnvMaxTunnels     = "APP_PLUGIN_EGRESS_MAX_TUNNELS"
	EnvBytesPerMinute = "APP_PLUGIN_EGRESS_BYTES_PER_MINUTE"
	EnvAllowPrivate   = "APP_PLUGIN_EGRESS_ALLOW_PRIVATE"
)

// Environment variable names for the sidecar policy channel.
const (
	EnvPolicySocket = "APP_PLUGIN_EGRESS_POLICY_SOCKET"
	EnvPolicyCache  = "APP_PLUGIN_EGRESS_POLICY_CACHE"
	EnvListen       = "APP_PLUGIN_EGRESS_LISTEN"
)
