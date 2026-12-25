//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// runningProcess opens pid and returns the handle only while the process has not exited.
func runningProcess(pid int) (windows.Handle, bool) {
	if pid <= 0 {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // a positive process id
	if err != nil {
		return 0, false
	}
	if ev, err := windows.WaitForSingleObject(h, 0); err != nil || ev != uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CloseHandle(h)
		return 0, false
	}
	return h, true
}

// sameImage reports whether h runs an executable with this one's name.
func sameImage(h windows.Handle) bool {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf)) //nolint:gosec // fixed small size
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	self, err := os.Executable()
	return err == nil && strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), filepath.Base(self))
}

// Windows reuses process ids quickly, so a bare pid match is not enough.
func processAlive(pid int) bool {
	h, ok := runningProcess(pid)
	if !ok {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return sameImage(h)
}

func terminateProcess(pid int) error {
	return errors.New("stopping from another terminal is not supported on Windows: press Ctrl-C in the terminal running dev")
}
