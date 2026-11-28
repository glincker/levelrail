//go:build addons_dev

package addons

// Dev trust roots work only in a build tagged addons_dev; no release build sets it.
const devKeysAllowed = true
