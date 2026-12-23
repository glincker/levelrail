package dockerguard

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestDeviceFSResolve(t *testing.T) {
	host := fstest.MapFS{
		"char":  {Mode: fs.ModeDevice | fs.ModeCharDevice},
		"block": {Mode: fs.ModeDevice},
		"file":  {},
	}
	links := map[string]string{"/dev/ttyUSB1": "/dev/ttyUSB0", "/dev/ttyUSB2": "/dev/sda", "/dev/video1": "/dev/ttyUSB0"}
	kinds := map[string]string{"/dev/ttyUSB0": "char", "/dev/video0": "block", "/dev/video2": "file", "/dev/dri/renderD128": "char"}
	view := DeviceFS{
		EvalSymlinks: func(p string) (string, error) {
			if to, ok := links[p]; ok {
				return to, nil
			}
			if _, ok := kinds[p]; ok {
				return p, nil
			}
			return "", fs.ErrNotExist
		},
		Stat: func(p string) (fs.FileInfo, error) { return host.Stat(kinds[p]) },
	}
	tests := []struct {
		path, want string
		blind      bool
	}{
		{path: "/dev/ttyUSB0", want: "/dev/ttyUSB0"},
		{path: "/dev/ttyUSB1", want: "/dev/ttyUSB0"},
		{path: "/dev/dri/renderD128", want: "/dev/dri/renderD128"},
		{path: "/dev/ttyUSB2"},
		{path: "/dev/video1"},
		{path: "/dev/video0"},
		{path: "/dev/video2"},
		{path: "/dev/ttyACM0"},
		{path: "/dev/ttyACM0", blind: true},
		{path: "/dev/ttyUSB0", blind: true},
		{path: "/dev", blind: true},
		{path: "/dev/dri", blind: true},
		{path: "/dev/dri/card0", blind: true},
		{path: "/dev/sda", blind: true},
		{path: "/dev/nvme0n1", blind: true},
		{path: "/dev/mem", blind: true},
		{path: "/dev/kmem", blind: true},
		{path: "/dev/dri/../mem", blind: true},
		{path: "/dev//video0", blind: true},
		{path: "/dev/video0/../sda", blind: true},
		{path: "/dev/video0:/dev/sda", blind: true},
		{path: "/dev/video0\n", blind: true},
		{path: "dev/video0", blind: true},
	}
	for _, tt := range tests {
		v := view
		v.Blind = tt.blind
		got, err := v.Resolve(tt.path)
		if got != tt.want {
			t.Errorf("Resolve(%q blind=%v) = %q, %v; want %q", tt.path, tt.blind, got, err, tt.want)
		}
		if tt.want == "" && !errors.Is(err, ErrDeviceNotAllowed) {
			t.Errorf("Resolve(%q) error = %v, want ErrDeviceNotAllowed", tt.path, err)
		}
	}
}

func TestHostDevicesHidden(t *testing.T) {
	for _, tt := range []struct {
		env, marker string
		want        bool
	}{
		{},
		{env: "unix:///var/run/docker.sock"},
		{env: "tcp://10.0.0.2:2376", want: true},
		{env: "ssh://root@host", want: true},
		{marker: "/.dockerenv", want: true},
		{marker: "/run/.containerenv", want: true},
	} {
		got := hostDevicesHidden(
			func(k string) string {
				if k == "DOCKER_HOST" {
					return tt.env
				}
				return ""
			},
			func(p string) bool { return p == tt.marker })
		if got != tt.want {
			t.Errorf("hidden(env=%q marker=%q) = %v, want %v", tt.env, tt.marker, got, tt.want)
		}
	}
}

func TestHasContainerMarker(t *testing.T) {
	for marker, want := range map[string]bool{"": false, "/.dockerenv": true, "/run/.containerenv": true, "/run/other": false} {
		if got := hasContainerMarker(func(p string) bool { return p == marker }); got != want {
			t.Errorf("marker %q: got %v, want %v", marker, got, want)
		}
	}
}
