package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/hostsysctl"
)

func TestSysctlFixWiring(t *testing.T) {
	cases := []struct {
		name string
		env  fixit.HostEnv
		want string
	}{
		{"root under systemd", fixit.HostEnv{Mode: fixit.RunSystemd, Root: true}, "262144"},
		{"refused in Docker", fixit.HostEnv{Mode: fixit.RunDocker, Root: true}, "65530"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prev := hostSysctl
			hostSysctl = hostsysctl.Host{ProcSys: t.TempDir(), Dir: t.TempDir()}
			t.Cleanup(func() { hostSysctl = prev })
			live := filepath.Join(hostSysctl.ProcSys, "vm", "max_map_count")
			if err := os.MkdirAll(filepath.Dir(live), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(live, []byte("65530\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f := (&Router{}).sysctlFix(func() fixit.HostEnv { return c.env })
			err := f.Run(context.Background(), fixit.Input{})
			if (err != nil) != (c.want == "65530") {
				t.Fatalf("run: %v", err)
			}
			got, _ := os.ReadFile(live) //nolint:gosec // G304: test temp file
			if strings.TrimSpace(string(got)) != c.want {
				t.Errorf("value = %s, want %s", got, c.want)
			}
		})
	}
}
