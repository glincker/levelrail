package hwhealth

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCollectFindsFailingHardware(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proc/mdstat", "Personalities : [raid1]\nmd0 : active raid1 sda1[0]\n      100 blocks [2/1] [U_]\n\nmd1 : active raid1 sdb2[1] sda2[0]\n      100 blocks [2/2] [UU]\n")
	write(t, root, "proc/self/mountinfo",
		"20 1 8:1 / / ro,relatime shared:1 - ext4 /dev/sda1 rw\n"+
			"21 20 8:2 / /data rw,relatime - ext4 /dev/sda2 ro,errors=remount-ro\n"+
			"22 20 8:2 /sub /data/sub rw - ext4 /dev/sda2 ro\n"+
			"23 20 7:0 / /snap/x ro - squashfs /dev/loop0 ro\n")
	write(t, root, "sys/devices/system/edac/mc/mc0/ue_count", "1\n")
	write(t, root, "sys/devices/system/edac/mc/mc0/ce_count", "7\n")
	write(t, root, "sys/class/thermal/thermal_zone0/temp", "91500\n")
	write(t, root, "sys/class/thermal/thermal_zone0/type", "x86_pkg_temp\n")
	write(t, root, "sys/class/thermal/thermal_zone1/temp", "0\n")

	got := Collect(root)
	if !reflect.DeepEqual(got.DegradedArrays, []string{"md0"}) {
		t.Fatalf("degraded = %v", got.DegradedArrays)
	}
	// "/" is read only in this process's view alone, so it must not be reported.
	if !reflect.DeepEqual(got.ReadOnlyMounts, []string{"/data"}) {
		t.Fatalf("read only = %v", got.ReadOnlyMounts)
	}
	if got.UncorrectedMem != 1 || got.CorrectedMem != 7 {
		t.Fatalf("memory errors = %d %d", got.UncorrectedMem, got.CorrectedMem)
	}
	if got.HottestZone != (Zone{Name: "x86_pkg_temp", Celsius: 91.5}) {
		t.Fatalf("hottest = %+v", got.HottestZone)
	}
}

func TestCollectWithoutSourcesKnowsNothing(t *testing.T) {
	if got := Collect(t.TempDir()); got.Sources != 0 || got.TemperatureRead {
		t.Fatalf("report = %+v", got)
	}
}
