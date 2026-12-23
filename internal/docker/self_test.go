package docker

import (
	"os"
	"strings"
	"testing"
)

func TestDetectSelf(t *testing.T) {
	id, outer := strings.Repeat("ab12", 16), strings.Repeat("cd34", 16)
	const mounts, cgroup = "/proc/self/mountinfo", "/proc/self/cgroup"
	for name, tc := range map[string]struct {
		files    map[string]string
		marker   string
		hostname string
		want     Self
	}{
		"host network, NAS data path": {
			files:    map[string]string{mounts: "812 790 0:42 /@docker/containers/" + id + "/hostname /etc/hostname rw,relatime - btrfs /dev/md2 rw\n", cgroup: "0::/\n"},
			hostname: "nas", want: Self{ID: id, InContainer: true},
		},
		"another container's directory is mounted elsewhere": {
			files:    map[string]string{mounts: "812 790 0:42 /docker/containers/" + outer + "/x.log /logs/x.log rw - ext4 /dev/sda rw\n", cgroup: "0::/\n"},
			hostname: "nas", marker: "/.dockerenv", want: Self{InContainer: true},
		},
		"cgroup v1, nested engine": {
			files: map[string]string{cgroup: "4:memory:/docker/" + outer + "/docker/" + id + "\n"}, hostname: "nas", want: Self{ID: id, InContainer: true},
		},
		"systemd cgroup": {
			files: map[string]string{cgroup: "0::/system.slice/docker-" + id + ".scope\n"}, hostname: "nas", want: Self{ID: id, InContainer: true},
		},
		"bridge network hostname": {hostname: id[:12], marker: "/.dockerenv", want: Self{ID: id[:12], InContainer: true}},
		"plain host service": {
			files: map[string]string{cgroup: "0::/system.slice/levelrail.service\n"}, hostname: "server-with-a-name", want: Self{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			read := func(p string) ([]byte, error) {
				if s, ok := tc.files[p]; ok {
					return []byte(s), nil
				}
				return nil, os.ErrNotExist
			}
			if got := detectSelf(read, func(p string) bool { return p == tc.marker }, tc.hostname); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
