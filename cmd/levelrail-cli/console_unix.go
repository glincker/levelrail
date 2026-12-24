//go:build !windows

package main

import "os"

// enableConsoleANSI is a no-op: terminals here draw escape sequences already.
func enableConsoleANSI(...*os.File) (restore func()) { return func() {} }
