package pipeline

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type cacheVolRuntime struct {
	*fakeRuntime
	vols    []docker.NamedVolume
	removed []string
}

func (c *cacheVolRuntime) ListVolumesByPrefix(_ context.Context, prefix string) ([]docker.NamedVolume, error) {
	var out []docker.NamedVolume
	for _, v := range c.vols {
		if strings.HasPrefix(v.Name, prefix) {
			out = append(out, v)
		}
	}
	return out, nil
}

func (c *cacheVolRuntime) RemoveVolume(_ context.Context, name string) error {
	c.removed = append(c.removed, name)
	return nil
}

func cacheVolEngine(t *testing.T, limit int64, vols []docker.NamedVolume) (*Engine, *cacheVolRuntime) {
	t.Helper()
	h := newHarness(t, okHandler)
	rt := &cacheVolRuntime{fakeRuntime: h.rt, vols: vols}
	e := New(Config{
		Store: h.db, Actions: h.act, NamePrefix: "t", NewID: func() string { return "x" },
		Runtime:          func(string) (Runtime, error) { return rt, nil },
		CacheVolumeLimit: func(context.Context) int64 { return limit },
	})
	t.Cleanup(e.Close)
	return e, rt
}

func TestPruneCacheVolumesEvictsOldestUnusedFirst(t *testing.T) {
	t.Parallel()
	e, rt := cacheVolEngine(t, 250, []docker.NamedVolume{
		{Name: "t-plcache-web-a-1", SizeBytes: 100, CreatedAt: "2026-01-01T00:00:00Z", Mounted: true},
		{Name: "t-plcache-web-b-2", SizeBytes: 100, CreatedAt: "2026-02-01T00:00:00Z"},
		{Name: "t-plprcache-web-c-3", SizeBytes: 100, CreatedAt: "2026-03-01T00:00:00Z"},
		{Name: "t-pl-other-ws", SizeBytes: 999, CreatedAt: "2026-01-01T00:00:00Z"},
	})
	dry, err := e.PruneCacheVolumes(context.Background(), true)
	if err != nil || len(dry.Removed) != 1 || dry.Removed[0].Name != "t-plcache-web-b-2" || len(rt.removed) != 0 {
		t.Fatalf("dry run = %+v err=%v removed=%v", dry, err, rt.removed)
	}
	res, err := e.PruneCacheVolumes(context.Background(), false)
	if err != nil || len(rt.removed) != 1 || rt.removed[0] != "t-plcache-web-b-2" || res.FreedBytes != 100 || res.Over != 0 {
		t.Fatalf("prune = %+v err=%v removed=%v", res, err, rt.removed)
	}
}

func TestPruneCacheVolumesNeverRemovesInUseAndZeroMeansNoCap(t *testing.T) {
	t.Parallel()
	vols := []docker.NamedVolume{
		{Name: "t-plcache-web-a-1", SizeBytes: 500, CreatedAt: "2026-01-01T00:00:00Z", Mounted: true},
	}
	e, rt := cacheVolEngine(t, 100, vols)
	res, err := e.PruneCacheVolumes(context.Background(), false)
	if err != nil || len(rt.removed) != 0 || res.Over != 400 {
		t.Fatalf("in use volume: %+v err=%v removed=%v", res, err, rt.removed)
	}
	e2, rt2 := cacheVolEngine(t, 0, vols)
	if _, err := e2.PruneCacheVolumes(context.Background(), false); err != nil || len(rt2.removed) != 0 {
		t.Fatalf("no cap must evict nothing: err=%v removed=%v", err, rt2.removed)
	}
}

func TestRemoveAppCacheVolumesOnlyOwnedAndUnmounted(t *testing.T) {
	t.Parallel()
	e, rt := cacheVolEngine(t, 0, []docker.NamedVolume{
		{Name: "t-plcache-web-a-1", Owner: "web"},
		{Name: "t-plprcache-web-a-2", Owner: "web"},
		{Name: "t-plcache-web-api-a-3", Owner: "web-api"},
		{Name: "t-plcache-web-busy-4", Owner: "web", Mounted: true},
		{Name: "t-plcache-unlabeled-5"},
	})
	n, err := e.RemoveAppCacheVolumes(context.Background(), "web")
	if err != nil || n != 2 || len(rt.removed) != 2 || rt.removed[0] != "t-plcache-web-a-1" || rt.removed[1] != "t-plprcache-web-a-2" {
		t.Fatalf("removed = %d %v err=%v", n, rt.removed, err)
	}
}

func TestRemoveAppCacheVolumesByNameWithoutLabels(t *testing.T) {
	t.Parallel()
	e, _ := cacheVolEngine(t, 0, nil)
	cases := []struct {
		name    string
		vol     docker.NamedVolume
		removed bool
	}{
		{"owned", docker.NamedVolume{Name: e.cacheVolume("app1", "go-build")}, true},
		{"owned pr", docker.NamedVolume{Name: e.prCacheVolume("app1", "npm")}, true},
		{"prefix collision", docker.NamedVolume{Name: e.cacheVolume("app1-x", "go")}, false},
		{"digit collision", docker.NamedVolume{Name: e.cacheVolume("app10", "go")}, false},
		{"mounted", docker.NamedVolume{Name: e.cacheVolume("app1", "busy"), Mounted: true}, false},
		{"pr name under trusted kind", docker.NamedVolume{Name: strings.Replace(e.prCacheVolume("app1", "x"), "plprcache", "plcache", 1)}, false},
	}
	vols := make([]docker.NamedVolume, 0, len(cases))
	for _, c := range cases {
		vols = append(vols, c.vol)
	}
	e, rt := cacheVolEngine(t, 0, vols)
	if _, err := e.RemoveAppCacheVolumes(context.Background(), "app1"); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, n := range rt.removed {
		got[n] = true
	}
	for _, c := range cases {
		if got[c.vol.Name] != c.removed {
			t.Errorf("%s: removed=%v want %v", c.name, got[c.vol.Name], c.removed)
		}
	}
}
