//go:build !windows

package fsacl

import "os"

// Protect does nothing outside Windows: callers create the path with a 0600 or 0700 mode.
func Protect(string) error { return nil }

// ProtectLocal does nothing outside Windows, like Protect.
func ProtectLocal(string) error { return nil }

// CheckOwner does nothing outside Windows, where callers check uid ownership themselves.
func CheckOwner(string) error { return nil }

// MkdirPrivate creates dir as 0700 outside Windows.
func MkdirPrivate(dir string) error { return os.MkdirAll(dir, 0o700) }

// SingleLink does nothing outside Windows.
func SingleLink(*os.File) error { return nil }
