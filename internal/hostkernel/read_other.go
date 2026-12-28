//go:build !linux

package hostkernel

import "time"

// Read reports that only Linux hosts have a readable kernel log.
func Read(since time.Time) Report {
	return Report{Since: since, Events: []Event{}, Reason: "the kernel log is read on Linux hosts only"}
}
