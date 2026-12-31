//go:build darwin

package main

import (
	"os"
	"syscall"
)

// sfDataless marks a file whose content macOS has moved to the cloud.
const sfDataless = 0x40000000

func isDataless(path string) bool {
	// ref: 64ab68d8d224
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Flags&sfDataless != 0
}
