package fixit

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/hostsysctl"
)

func TestSysctlFix(t *testing.T) {
	root := HostEnv{Mode: RunSystemd, Root: true}
	low := []hostsysctl.Change{{Name: "vm.max_map_count", Old: 65530, New: 262144, File: "/etc/sysctl.d/x.conf"}}
	cases := []struct {
		name    string
		env     HostEnv
		changes []hostsysctl.Change
		planErr error
		failing bool
		kind    Kind
		applied bool
	}{
		{"root under systemd", root, low, nil, true, "", true},
		{"docker", HostEnv{Mode: RunDocker, Root: true}, low, nil, true, KindGuided, false},
		{"not root", HostEnv{Mode: RunSystemd}, low, nil, true, KindGuided, false},
		{"foreign file", root, low, errors.New("not ours"), true, KindManual, false},
		{"nothing low", root, nil, nil, false, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			applied := false
			f := SysctlFix(SysctlDeps{
				Host:  func() HostEnv { return c.env },
				Plan:  func(context.Context) ([]hostsysctl.Change, error) { return c.changes, c.planErr },
				Apply: func([]hostsysctl.Change) error { applied = true; return nil },
			})
			a, err := f.Detect(context.Background())
			if err != nil || a.Failing != c.failing || a.Kind != c.kind {
				t.Fatalf("detect = %+v, %v", a, err)
			}
			if (c.kind == KindGuided) != (a.Command != "") {
				t.Errorf("command = %q", a.Command)
			}
			err = f.Run(context.Background(), Input{})
			if applied != c.applied || (err == nil) != c.applied {
				t.Errorf("applied = %v, err = %v", applied, err)
			}
			if !f.NoStanding {
				t.Error("must not run unattended")
			}
		})
	}
}
