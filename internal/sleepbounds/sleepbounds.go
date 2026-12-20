// Package sleepbounds holds the default idle period limits shared by the
// server and the CLI, so neither duplicates the numbers.
package sleepbounds

const (
	// DefaultIdleMinMinutes is the shortest idle period before an app may sleep.
	DefaultIdleMinMinutes = 5
	// DefaultIdleMaxMinutes is the longest, one week.
	DefaultIdleMaxMinutes = 7 * 24 * 60
)

// ref: ae12a4756443
