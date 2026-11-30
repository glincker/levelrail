// Package fsacl makes a file or directory private to the agent on hosts where
// a Unix mode is not enough. On Unix the callers' 0600 and 0700 modes already
// do this, so Protect does nothing there; on Windows it sets an explicit,
// protected DACL because Chmod only toggles the read-only attribute (ADR 093).
package fsacl
