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

func TestCollectIgnoresEmptyBaysInDSMSystemArrays(t *testing.T) {
	arr := func(name, members, slots string) string {
		return name + " : active raid1 " + members + "\n      2097088 blocks " + slots + "\n\n"
	}
	data := "md2 : active raid1 sata1p3[0]\n      971940544 blocks super 1.2 [1/1] [U]\n\n"
	healthy0 := arr("md0", "sata1p1[0]", "[4/1] [U___]")
	healthy1 := arr("md1", "sata1p2[0]", "[4/1] [U___]")
	cases := []struct {
		name, mdstat string
		dsm          bool
		want         []string
	}{
		{"one drive in four bays", data + healthy1 + healthy0, true, nil},
		{"not DSM", data + healthy1 + healthy0, false, []string{"md1", "md0"}},
		{"legacy sd names, five of eight bays", arr("md1", "sda2[0] sdb2[1] sdc2[2] sdd2[3] sde2[4]", "[8/5] [UUUUU___]"), true, nil},
		{"failed member", arr("md0", "sata1p1[0] sata2p1[1](F)", "[4/1] [U___]") + arr("md1", "sata1p2[0] sata2p2[1]", "[4/2] [UU__]"), true, []string{"md0"}},
		{"rebuilding member", arr("md1", "sata1p2[0] sata2p2[1]", "[4/1] [U___]"), true, []string{"md1"}},
		{"disk dropped from swap only", healthy0 + arr("md1", "sata2p2[0]", "[4/1] [_U__]"), true, []string{"md0", "md1"}},
		{"data disk missing from system mirror", healthy0 + arr("md2", "sata1p3[0] sata2p3[1]", "[2/2] [UU]"), true, []string{"md0"}},
		{"expansion and cache disks", healthy0 + arr("md2", "sata1p3[0] sdea3[1]", "[2/2] [UU]") + arr("md3", "nvme0n1p1[0]", "[1/1] [U]"), true, nil},
		{"degraded data array", healthy0 + healthy1 + arr("md2", "sata1p3[0]", "[2/1] [U_]"), true, []string{"md2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "proc/mdstat", "Personalities : [raid1]\n"+tc.mdstat+"unused devices: <none>\n")
			if tc.dsm {
				write(t, root, "proc/sys/kernel/syno_hw_version", "DS423+\n")
			}
			if got := Collect(root).DegradedArrays; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("degraded = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCollectSkipsReadOnlyByDesign(t *testing.T) {
	cases := []struct {
		name, mountinfo string
		want            []string
	}{
		{"immutable root and its bind mounts", "20 1 8:1 / / ro - ext4 /dev/sda1 ro\n21 20 8:1 /usr /usr ro - ext4 /dev/sda1 ro\n", nil},
		{"read only usr partition", "20 1 8:1 / / rw - ext4 /dev/sda1 rw\n21 20 8:2 / /usr ro - ext4 /dev/sda2 ro\n", nil},
		{"usr forced read only", "20 1 8:1 / / rw - ext4 /dev/sda1 rw\n21 20 8:2 / /usr rw - ext4 /dev/sda2 ro\n", []string{"/usr"}},
		{"our os-release mount", "20 1 8:1 /etc/os-release /host/etc/os-release ro - ext4 /dev/sda1 ro\n", nil},
		{"root forced read only", "20 1 8:1 / / rw - ext4 /dev/sda1 ro\n", []string{"/"}},
		{"failing root under a sandbox", "20 1 8:1 / / ro - ext4 /dev/sda1 ro,errors=remount-ro\n", []string{"/"}},
		{"emergency read only root", "20 1 8:1 / / ro - ext4 /dev/sda1 rw,emergency_ro\n", []string{"/"}},
	}
	for _, tc := range cases {
		root := t.TempDir()
		write(t, root, "proc/self/mountinfo", tc.mountinfo)
		if got := Collect(root).ReadOnlyMounts; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: read only = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestLimitIfContainedMarksPartialCoverage(t *testing.T) {
	root := t.TempDir()
	var r Report
	if r.LimitIfContained(root); r.SMART.Unavailable != "" {
		t.Fatalf("host marked: %q", r.SMART.Unavailable)
	}
	write(t, root, ".dockerenv", "")
	if r.LimitIfContained(root); r.SMART.Unavailable != ReasonContained {
		t.Fatalf("container not marked: %q", r.SMART.Unavailable)
	}
}
