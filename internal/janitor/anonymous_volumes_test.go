package janitor

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type anonDocker struct {
	*fakeDocker
	pruned int
}

func (d *anonDocker) ListDanglingAnonymousVolumes(context.Context) ([]docker.AnonymousVolume, error) {
	return []docker.AnonymousVolume{{Name: "aaaa", SizeBytes: 5}, {Name: "bbbb", SizeBytes: 7}}, nil
}

func (d *anonDocker) PruneAnonymousVolumes(context.Context) (docker.PruneVolumesResult, error) {
	d.pruned++
	return docker.PruneVolumesResult{Removed: []string{"aaaa", "bbbb"}, ReclaimedBytes: 12}, nil
}

func runAnon(t *testing.T, mutate func(*Policy), opts Options) (*anonDocker, StageResult, []string) {
	t.Helper()
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	d := &anonDocker{fakeDocker: &fakeDocker{}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, d.fakeDocker, 80, []docker.NamedVolume{{Name: "db-main-data", SizeBytes: 99}}, &now, &removed)
	e.Docker = d
	p := DefaultPolicy()
	p.DryRun = false
	mutate(&p)
	if err := SavePolicy(context.Background(), fs, p, "t", now); err != nil {
		t.Fatal(err)
	}
	rep, err := e.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return d, stage(t, rep, StageVolumes), removed
}

func anonItem(t *testing.T, r StageResult) Item {
	t.Helper()
	for _, it := range r.Items {
		if it.Name == "2 anonymous volumes" {
			return it
		}
	}
	t.Fatalf("no anonymous volume item in %+v", r.Items)
	return Item{}
}

func TestAnonymousVolumes_DryRunListsAndRemovesNothing(t *testing.T) {
	d, res, removed := runAnon(t, func(p *Policy) { p.DeleteOrphanVolumes = true }, Options{Trigger: TriggerManual, DryRun: true})
	if d.pruned != 0 || len(removed) != 0 {
		t.Fatalf("dry run removed: pruned=%d removed=%v", d.pruned, removed)
	}
	if it := anonItem(t, res); it.Action != ActionWouldRemove || it.SizeBytes != 12 || !strings.HasSuffix(it.Detail, ": aaaa, bbbb") {
		t.Fatalf("item = %+v", it)
	}
}

func TestAnonymousVolumes_OffByDefaultKeepsThem(t *testing.T) {
	d, res, _ := runAnon(t, func(*Policy) {}, Options{Trigger: TriggerManual})
	if d.pruned != 0 {
		t.Fatal("pruned without the operator enabling volume deletion")
	}
	if it := anonItem(t, res); it.Action != ActionKept {
		t.Fatalf("item = %+v", it)
	}
}

func TestAnonymousVolumes_RemovedOnlyWhenEnabled_NeverNamed(t *testing.T) {
	d, res, removed := runAnon(t, func(p *Policy) { p.DeleteOrphanVolumes = true }, Options{Trigger: TriggerManual})
	if d.pruned != 1 {
		t.Fatalf("pruned = %d, want 1", d.pruned)
	}
	if it := anonItem(t, res); it.Action != ActionRemoved {
		t.Fatalf("item = %+v", it)
	}
	if len(removed) != 0 {
		t.Fatalf("named volumes removed: %v", removed)
	}
}

func TestAnonymousVolumes_PressureKeepsThemWhenDeletionOff(t *testing.T) {
	d, res, removed := runAnon(t, func(*Policy) {}, Options{Trigger: TriggerManual, Force: true})
	if d.pruned != 0 || len(removed) != 0 {
		t.Fatalf("pressure pruned volumes with deletion off: pruned=%d removed=%v", d.pruned, removed)
	}
	found := false
	for _, it := range res.Items {
		if it.Action == ActionRemoved {
			t.Fatalf("removed item with deletion off: %+v", it)
		}
		if it.Action == ActionKept && strings.Contains(it.Detail, "deletion is off") {
			found = true
		}
	}
	if !found {
		t.Fatalf("run record must say volumes were skipped: %+v", res.Items)
	}
}

func TestAnonymousVolumes_PressureStillPrunesWhenEnabled(t *testing.T) {
	d, _, _ := runAnon(t, func(p *Policy) { p.DeleteOrphanVolumes = true }, Options{Trigger: TriggerManual, Force: true})
	if d.pruned != 1 {
		t.Fatalf("pruned = %d, want 1", d.pruned)
	}
}

func TestAnonymousVolumes_PressureDryRunDeletesNothing(t *testing.T) {
	d, _, removed := runAnon(t, func(p *Policy) { p.DeleteOrphanVolumes = true }, Options{Trigger: TriggerManual, Force: true, DryRun: true})
	if d.pruned != 0 || len(removed) != 0 {
		t.Fatalf("dry run deleted: pruned=%d removed=%v", d.pruned, removed)
	}
}

func TestAnonymousVolumes_DryRunMatchesRealRunWhenDeletionOff(t *testing.T) {
	_, res, _ := runAnon(t, func(*Policy) {}, Options{Trigger: TriggerManual, DryRun: true})
	if it := anonItem(t, res); it.Action != ActionKept {
		t.Fatalf("dry run promised removal that a real run skips: %+v", it)
	}
}

type unownedDocker struct{ *keepDocker }

func (unownedDocker) ListUnownedAnonymousVolumes(context.Context) ([]docker.AnonymousVolume, error) {
	return []docker.AnonymousVolume{{Name: "cccc", SizeBytes: 3}}, nil
}

func TestForeignImagesAndVolumesAreReportedAsSkipped(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	kd := &keepDocker{fakeDocker: &fakeDocker{}, recs: []docker.ImageRecord{{ID: "sha256:abababababababab", SizeBytes: 8}}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, kd.fakeDocker, 5, nil, &now, &removed)
	e.Docker = unownedDocker{kd}
	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual, DryRun: true, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	for st, name := range map[Stage]string{StageImages: "1 other images", StageVolumes: "1 anonymous volumes of unknown owner"} {
		items := stage(t, rep, st).Items
		if !slices.ContainsFunc(items, func(it Item) bool {
			return it.Name == name && it.Count == 1 && it.Action == ActionKept && it.Detail == skippedForeign
		}) {
			t.Errorf("%s items = %+v, want a skipped row %q", st, items, name)
		}
	}
}
