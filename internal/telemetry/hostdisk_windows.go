//go:build windows

package telemetry

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// diskSpaceBytes reports the size and used bytes of the volume holding path.
func diskSpaceBytes(path string) (total, used int64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, fmt.Errorf("telemetry: disk path %q: %w", path, err)
	}
	var freeToCaller, size, free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeToCaller, &size, &free); err != nil {
		return 0, 0, fmt.Errorf("telemetry: GetDiskFreeSpaceEx %q: %w", path, err)
	}
	//nolint:gosec // volume sizes are far below math.MaxInt64
	return int64(size), int64(size - free), nil
}
