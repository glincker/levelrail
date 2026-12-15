package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/glincker/levelrail/internal/bundle"
)

// hostCheck is one line of the offline install dry run.
type hostCheck struct {
	Name   string
	OK     bool
	Detail string
}

// bundleDiskFactor is how many times the bundle size must be free: the tar,
// the unpacked images and the loaded layers coexist during an install.
func bundleDiskFactor(getenv func(string) string) int64 {
	// ref: 3d2d98a21632
	if n, err := strconv.ParseInt(getenv("LEVELRAIL_BUNDLE_DISK_FACTOR"), 10, 64); err == nil && n > 0 {
		return n
	}
	return 3
}

// bundleHostChecks answers "will this bundle install here" before the trip.
func bundleHostChecks(m *bundle.Manifest, bundleBytes, freeBytes, factor int64, hostArch string) []hostCheck {
	archOK := false
	for _, a := range m.Arch {
		if a == hostArch {
			archOK = true
		}
	}
	need := bundleBytes * factor
	return []hostCheck{
		{Name: "architecture", OK: archOK, Detail: fmt.Sprintf("bundle carries %v, this host is %s", m.Arch, hostArch)},
		{Name: "disk space", OK: freeBytes >= need, Detail: fmt.Sprintf("%s free, about %s needed", humanBytes(freeBytes), humanBytes(need))},
	}
}

// failedHostChecks prints every check and returns an error naming the failures.
func failedHostChecks(out interface{ Write([]byte) (int, error) }, checks []hostCheck) error {
	failed := 0
	for _, c := range checks {
		mark := "ok  "
		if !c.OK {
			mark, failed = "FAIL", failed+1
		}
		_, _ = fmt.Fprintf(out, "%s %-13s %s\n", mark, c.Name, c.Detail)
	}
	if failed > 0 {
		return fmt.Errorf("this host cannot install the bundle: %d check(s) failed", failed)
	}
	return nil
}

func bundleFileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}
