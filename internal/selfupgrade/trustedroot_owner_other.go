//go:build !unix

package selfupgrade

import "os"

// Ownership cannot be proven here, so nothing is auto-detected.
func fileOwnedByRoot(os.FileInfo) bool { return false }

// ref: 047e261341c4
