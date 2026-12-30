//go:build darwin

package main

import (
	"os"
	"syscall"
)

var ownerUID = func(path string) (int, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}

// ref: c34f0e330baa
