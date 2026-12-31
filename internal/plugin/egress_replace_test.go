package plugin

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type pullingDocker struct {
	*fakeDocker
	err    error
	pulled []string
}

func (p *pullingDocker) PullImage(_ context.Context, ref string, _ *docker.RegistryAuth) error {
	p.pulled = append(p.pulled, ref)
	return p.err
}

func TestSidecarReplacedOnlyWhenImageChangesAndPulls(t *testing.T) {
	ctx := context.Background()
	h, _ := proxyHarness(t)
	dk := &pullingDocker{fakeDocker: h.dk}
	h.m.docker = dk
	ensure := func() string {
		t.Helper()
		if err := h.m.ensureSidecar(ctx); err != nil {
			t.Fatal(err)
		}
		st, err := dk.InspectByName(ctx, h.m.egressName())
		if err != nil || st == nil || !st.Running {
			t.Fatalf("sidecar %+v err %v", st, err)
		}
		return st.ID
	}
	first := ensure()
	if ensure() != first || len(dk.pulled) != 0 {
		t.Fatal("an unchanged image must not be pulled or replaced")
	}

	h.m.cfg.EgressImage = "registry.example.com/levelrail:v2"
	dk.err = errors.New("registry down")
	if ensure() != first || len(dk.removed) != 0 {
		t.Fatal("a failed pull must keep the old sidecar")
	}

	dk.err = nil
	if ensure() == first || len(dk.removed) != 1 {
		t.Fatal("a new image must replace the sidecar")
	}
}
