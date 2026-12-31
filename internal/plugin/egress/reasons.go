package egress

// Denial reasons passed to the deny callback.
const (
	ReasonUnknownCaller = "unknown_caller"
	ReasonHostNotListed = "host_not_allowed"
	ReasonBlockedAddr   = "blocked_address"
	ReasonResolveFailed = "resolve_failed"
	ReasonDialFailed    = "dial_failed"
	ReasonTunnelCap     = "too_many_tunnels"
	ReasonRateLimit     = "rate_limited"
	ReasonBadRequest    = "bad_request"
)
