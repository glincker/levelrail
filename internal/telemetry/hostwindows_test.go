//go:build windows

package telemetry

import (
	"os"
	"testing"
)

func TestPlatformHostMemoryWindows(t *testing.T) {
	total, avail, err := platformHostMemory()
	if err != nil {
		t.Fatal(err)
	}
	if total <= 0 || avail <= 0 || avail > total {
		t.Fatalf("total=%d available=%d", total, avail)
	}
}

func TestDiskSpaceBytesWindows(t *testing.T) {
	total, used, err := diskSpaceBytes(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if total <= 0 || used < 0 || used > total {
		t.Fatalf("total=%d used=%d", total, used)
	}
	if _, _, err := diskSpaceBytes(`Z:\levelrail-no-such-volume`); err == nil {
		t.Fatal("want an error for a missing volume")
	}
}
