package ingress

import "sync/atomic"

// DefaultAppState is what the last applied ingress pass did with the default app.
type DefaultAppState struct {
	App    string
	Routed bool
	// Reason says why a named app is not routed.
	Reason string
	// HTTP is true when plain HTTP requests reach the app rather than a redirect.
	HTTP bool
	// HTTPS is true when unmatched TLS requests reach the app.
	HTTPS bool
	// Addresses are the IP addresses that got a certificate.
	Addresses []string
}

var defaultAppState atomic.Pointer[DefaultAppState]

// SetDefaultAppState records the outcome of an applied pass.
func SetDefaultAppState(s DefaultAppState) { defaultAppState.Store(&s) }

// CurrentDefaultAppState returns the last recorded outcome, false before any pass.
func CurrentDefaultAppState() (DefaultAppState, bool) {
	// ref: caa68cc95f72
	s := defaultAppState.Load()
	if s == nil {
		return DefaultAppState{}, false
	}
	return *s, true
}
