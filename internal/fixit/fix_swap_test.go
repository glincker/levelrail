package fixit

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/hostswap"
)

func TestSwapFix(t *testing.T) {
	root := HostEnv{Mode: RunSystemd, Root: true}
	cases := []struct {
		name    string
		env     HostEnv
		planErr error
		kind    Kind
		applied bool
	}{
		{"root under systemd", root, nil, "", true},
		{"docker", HostEnv{Mode: RunDocker, Root: true}, nil, KindGuided, false},
		{"macOS or dev", HostEnv{Mode: RunDev, Root: true}, nil, KindGuided, false},
		{"not root", HostEnv{Mode: RunSystemd}, nil, KindGuided, false},
		{"existing swap or low disk", root, errors.New("not enough disk"), KindManual, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			applied := false
			f := SwapFix(SwapDeps{
				Host:   func() HostEnv { return c.env },
				Needed: func() bool { return true },
				Plan: func(context.Context) (hostswap.Plan, error) {
					return hostswap.Plan{Path: hostswap.DefaultPath, SizeMB: 2048}, c.planErr
				},
				Apply:   func(context.Context, hostswap.Plan) error { applied = true; return nil },
				Command: "swap --apply",
			})
			a, err := f.Detect(context.Background())
			if err != nil || !a.Failing || a.Kind != c.kind {
				t.Fatalf("detect = %+v, %v", a, err)
			}
			if (c.kind == KindGuided) != (a.Command != "") {
				t.Errorf("command = %q", a.Command)
			}
			err = f.Run(context.Background(), Input{})
			if applied != c.applied || (err == nil) != c.applied {
				t.Errorf("applied = %v, err = %v", applied, err)
			}
		})
	}
}
