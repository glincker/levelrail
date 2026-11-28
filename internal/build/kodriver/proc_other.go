//go:build windows

package kodriver

import (
	"os"
	"syscall"
)

// ko does not run on Windows; these stubs only keep the package compiling.
func procAttr() *syscall.SysProcAttr { return nil }

func terminateGroup(pid int) { killGroup(pid) }

func killGroup(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
