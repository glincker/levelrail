// Package usagemode holds the one list of usage modes. A mode only changes what is ranked first.
package usagemode

import "slices"

// The usage modes a person or instance can pick.
const (
	Server   = "server"
	Home     = "home"
	Hybrid   = "hybrid"
	Computer = "computer"
)

// All mirrors MODES in web/src/lib/usage/modes.ts.
var All = []string{Server, Home, Hybrid, Computer}

// Legacy mirrors LEGACY_MODES there: stored by older releases, still accepted, ranked like Hybrid.
var Legacy = []string{"laptop", "homelab", "vps-single", "vps-multi", "team-k8s", "iac"}

// Valid reports whether v may be stored.
func Valid(v string) bool {
	// ref: 679b4aaed7fc
	return slices.Contains(All, v) || slices.Contains(Legacy, v)
}

// Accepted lists every storable value, current ones first.
func Accepted() []string {
	return slices.Concat(All, Legacy)
}

// Normalize maps any stored value, including empty and legacy ones, to a current mode.
func Normalize(v string) string {
	if slices.Contains(All, v) {
		return v
	}
	return Hybrid
}

// LocalOnly reports whether the instance is only reachable from its own computer.
func LocalOnly(v string) bool {
	return v == Computer || v == "laptop"
}
