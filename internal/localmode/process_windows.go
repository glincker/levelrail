//go:build windows

package localmode

import (
	"time"

	"golang.org/x/sys/windows"
)

// Allows for clock granularity between a process creation time and the state written after it.
const startSlack = 2 * time.Second

// StartedBefore reports whether pid was created by when; a later process only reuses the id.
func StartedBefore(pid int, when time.Time) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // a positive process id
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return false
	}
	return !time.Unix(0, created.Nanoseconds()).After(when.Add(startSlack))
}
