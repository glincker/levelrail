package pipeline

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type orphanRuntime struct {
	*fakeRuntime
	vols    []docker.NamedVolume
	dropped []string
}

func (o *orphanRuntime) ListVolumesByPrefix(context.Context, string) ([]docker.NamedVolume, error) {
	return o.vols, nil
}

func (o *orphanRuntime) RemoveVolume(_ context.Context, name string) error {
	o.dropped = append(o.dropped, name)
	return nil
}

type brokenRunStore struct{ *store.DB }

func (brokenRunStore) GetPipelineRun(context.Context, string) (store.PipelineRun, error) {
	return store.PipelineRun{}, errors.New("database is locked")
}

func (brokenRunStore) GetPipelineRunIDByPrefix(context.Context, string) (string, error) {
	return "", errors.New("database is locked")
}

func TestOrphanSweepOnFirstTick(t *testing.T) {
	t.Parallel()
	const gone, kept = "t-pl-deadbeef-0000000a", "t-pl-cafe0000-0000000b"
	for name, broken := range map[string]bool{"missing run is removed": false, "store error keeps all": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, func(string) execResult { return execResult{} })
			h.e.cfg.NewID = func() string { return "cafe00000000" }
			h.start(h.save("version: 1\njobs:\n  t:\n    image: a\n    steps:\n      - run: echo hi\n"), StartOptions{})
			rt := &orphanRuntime{fakeRuntime: h.rt, vols: []docker.NamedVolume{
				{Name: gone + "-ws"}, {Name: "t-pl-deadbeef-art"}, {Name: "t-pl-cafe0000-art"}, {Name: "t-pl-web-data"},
			}}
			own := map[string]string{spec.InstanceLabelKey: "me"}
			for _, n := range []string{gone, kept, "t-pl-web"} {
				h.rt.containers[n] = docker.ContainerState{ID: n, Name: n, Labels: own}
			}
			h.e.cfg.InstanceID = "me"
			h.e.cfg.Runtime = func(string) (Runtime, error) { return rt, nil }
			if broken {
				h.e.cfg.Store = brokenRunStore{h.db}
			}

			h.e.reapOrphans(context.Background())

			wantRemoved, wantVols := []string{gone}, []string{gone + "-ws", "t-pl-deadbeef-art"}
			if broken {
				wantRemoved, wantVols = nil, nil
			}
			if !slices.Equal(h.rt.removed, wantRemoved) || !slices.Equal(rt.dropped, wantVols) {
				t.Fatalf("containers = %v, volumes = %v", h.rt.removed, rt.dropped)
			}
		})
	}
}
