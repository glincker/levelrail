package nodepreflight

import (
	"io/fs"
	"strings"
	"testing"
)

func files(m map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := m[p]; ok {
			return []byte(v), nil
		}
		return nil, fs.ErrNotExist
	}
}

func TestDetectHostPlatform(t *testing.T) {
	version := "majorversion=\"7\"\nproductversion=\"7.2.2\"\nbuildnumber=\"72806\"\n"
	tests := []struct {
		name  string
		files map[string]string
		root  string
		want  HostPlatform
	}{
		{"version file wins", map[string]string{dsmVersionFile: version, dmiVendorFile: "Synology Inc.\n"}, "/volume1/@docker",
			HostPlatform{PlatformSynology, "7.2.2-72806", ConfidenceConfirmed, SourceVersionFile}},
		{"dmi", map[string]string{dmiVendorFile: "Synology Inc.\n"}, "/var/lib/docker",
			HostPlatform{PlatformSynology, "", ConfidenceConfirmed, SourceDMI}},
		{"docker root only", nil, "/volume2/@docker", HostPlatform{PlatformSynology, "", ConfidenceProbable, SourceDockerRoot}},
		{"plain host", map[string]string{dmiVendorFile: "QEMU\n"}, "/var/lib/docker", HostPlatform{}},
		{"hostile version ignored", map[string]string{dsmVersionFile: "productversion=\"7 ; rm\"\n"}, "", HostPlatform{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectHostPlatform(files(tt.files), tt.root); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestHostFactsSanitized(t *testing.T) {
	if got := (HostPlatform{Kind: "other", Version: "1"}).Sanitized(); got != (HostPlatform{}) {
		t.Errorf("unknown kind kept: %+v", got)
	}
	p := HostPlatform{Kind: PlatformSynology, Version: "\x1b[2J", Confidence: "root", Source: "x"}.Sanitized()
	if p.Version != "" || p.Confidence != ConfidenceProbable || p.Source != "" {
		t.Errorf("platform not bounded: %+v", p)
	}
	c := DockerCapabilities{CgroupVersion: "9", StorageDriver: "a\nb", RootDir: strings.Repeat("a", maxRootDirLen+1)}.Sanitized()
	if c != (DockerCapabilities{}) {
		t.Errorf("caps not bounded: %+v", c)
	}
}
