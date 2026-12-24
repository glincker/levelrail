package offlinedrive

import (
	"errors"
	"testing"
)

func TestCheckMountsNeedsItsOwnSource(t *testing.T) {
	const info = `22 1 8:1 / / rw - ext4 /dev/sda1 rw
30 22 8:17 / /mnt/usb\040drive rw,nosuid - ext4 /dev/sdb1 rw
31 22 8:1 /srv /mnt/bind rw - ext4 /dev/sda1 rw
32 22 0:40 /@sub /mnt/subvol rw - btrfs /dev/sdc1 rw
33 22 0:41 /@data /data rw - btrfs /dev/sdc1 rw`
	others := []string{"/", "/data/levelrail"}
	if err := checkMounts(info, "/mnt/usb drive", others); err != nil {
		t.Fatalf("separate drive refused: %v", err)
	}
	for _, dir := range []string{"/mnt/bind", "/mnt/subvol", "/mnt/usb drive/sub", "/mnt/empty"} {
		if err := checkMounts(info, dir, others); !errors.Is(err, ErrSameDisk) {
			t.Errorf("%s: err = %v", dir, err)
		}
	}
}
