package macosrt

import (
	"errors"
	"strings"
	"testing"
)

func TestPreflight(t *testing.T) {
	sysctl := func(arm, hv, mem string) func(string) (string, error) {
		return func(n string) (string, error) {
			v := map[string]string{"hw.optional.arm64": arm, "kern.hv_support": hv, "hw.memsize": mem}[n]
			if v == "" {
				return "", errors.New("unknown")
			}
			return v, nil
		}
	}
	const gib8 = "8589934592"
	tests := []struct {
		name, arch, version, arm, hv, mem, want string
		free                                    int64
		intel                                   bool
	}{
		{name: "ready", arch: "arm64", version: "15.1", hv: "1", mem: gib8, free: 50},
		{name: "rosetta", arch: "amd64", arm: "1", version: "15.1", hv: "1", mem: gib8, free: 50},
		{name: "intel", arch: "amd64", version: "15.1", hv: "1", mem: gib8, free: 50, want: "Intel"},
		{name: "intel allowed", arch: "amd64", version: "15.1", hv: "1", mem: gib8, free: 50, intel: true},
		{name: "old macos", arch: "arm64", version: "12.0", hv: "1", mem: gib8, free: 50, want: "older than"},
		{name: "no hypervisor", arch: "arm64", version: "15.1", hv: "0", mem: gib8, free: 50, want: "hypervisor"},
		{name: "full disk", arch: "arm64", version: "15.1", hv: "1", mem: gib8, free: 3, want: "disk"},
		{name: "little memory", arch: "arm64", version: "15.1", hv: "1", mem: "4294967296", free: 50, want: "memory"},
		{name: "unreadable probes", arch: "arm64", version: "15.1", free: 50},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Preflight(Deps{
				GOARCH: tt.arch, MinMacOSMajor: 13, AllowIntel: tt.intel,
				Sysctl:    sysctl(tt.arm, tt.hv, tt.mem),
				Version:   func() (string, error) { return tt.version, nil },
				FreeBytes: func(string) (int64, error) { return tt.free * bytesPerGiB, nil },
			}, PreflightLimits{MinFreeGiB: 10, MinMemoryGiB: 8})
			if tt.want == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "login https://") {
				t.Fatalf("err = %v, want %q and the remote option", err, tt.want)
			}
		})
	}
}

func TestExplainLima(t *testing.T) {
	for msg, want := range map[string]string{
		"Virtualization is not available on this hardware":                  "virtualization",
		"failed to download: x509: certificate signed by unknown authority": "TLS",
		"failed to download the image":                                      "blocked",
	} {
		cause := errors.New(msg)
		got := ExplainLima(cause)
		if !errors.Is(got, cause) || !strings.Contains(got.Error(), want) {
			t.Errorf("%q: %v", msg, got)
		}
	}
	other := errors.New("exit status 1")
	if got := ExplainLima(other); got.Error() != other.Error() {
		t.Errorf("unrecognised error changed: %v", got)
	}
}
