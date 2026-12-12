package janitor

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeCtr struct {
	name     string
	size     int64
	labelled bool
}

// selectDocker applies the same selection to the plan and the prune, as the real client does.
type selectDocker struct {
	*fakeDocker
	ctrs []fakeCtr
	recs []docker.BuildCacheRecord
}

func (d *selectDocker) pick(keep []string) []fakeCtr {
	var out []fakeCtr
	for _, c := range d.ctrs {
		if !c.labelled || sliceHas(keep, c.name) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func sliceHas(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func (d *selectDocker) PlanContainerPrune(_ context.Context, keep []string) ([]docker.PlannedContainer, error) {
	var out []docker.PlannedContainer
	for _, c := range d.pick(keep) {
		out = append(out, docker.PlannedContainer{Name: c.name, SizeBytes: c.size})
	}
	return out, nil
}

func (d *selectDocker) PruneContainers(_ context.Context, keep []string) (docker.PruneContainersResult, error) {
	var r docker.PruneContainersResult
	for _, c := range d.pick(keep) {
		r.Removed = append(r.Removed, c.name)
		r.ReclaimedBytes += uint64(max(c.size, 0))
	}
	return r, nil
}

func (d *selectDocker) BuildCacheRecords(context.Context) ([]docker.BuildCacheRecord, error) {
	return d.recs, nil
}

func (d *selectDocker) PruneBuildCacheOlderThan(context.Context, time.Duration) (docker.PruneBuildCacheResult, error) {
	var r docker.PruneBuildCacheResult
	for _, c := range d.recs {
		if !c.Shared && !c.InUse {
			r.Removed = append(r.Removed, c.ID)
			r.ReclaimedBytes += uint64(max(c.SizeBytes, 0))
		}
	}
	return r, nil
}

func names(items []Item, action string) []string {
	var out []string
	for _, it := range items {
		if it.Action == action {
			out = append(out, it.Name)
		}
	}
	sort.Strings(out)
	return out
}

func TestContainerDryRunListsExactlyWhatTheRunRemoves(t *testing.T) {
	d := &selectDocker{fakeDocker: &fakeDocker{}, ctrs: []fakeCtr{
		{"lr-old", 10, true}, {"web", 20, true}, {"plain-docker-create", 30, false},
	}}
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, d.fakeDocker, 5, nil, &now, &removed)
	e.Docker = d

	dry, err := e.Run(context.Background(), Options{Trigger: TriggerManual, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	ran, err := e.Run(context.Background(), Options{Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	planned := names(stage(t, dry, StageContainers).Items, ActionWouldRemove)
	did := names(stage(t, ran, StageContainers).Items, ActionRemoved)
	if !reflect.DeepEqual(planned, did) || !reflect.DeepEqual(planned, []string{"lr-old"}) {
		t.Fatalf("dry %v, run %v, want [lr-old] both", planned, did)
	}
	for _, n := range planned {
		if strings.Contains(n, "plain") {
			t.Fatalf("unlabelled container listed: %s", n)
		}
	}
}

func TestBuildCacheDryRunReportsSharedWithReason(t *testing.T) {
	old := time.Now().Add(-30 * 24 * time.Hour)
	d := &selectDocker{fakeDocker: &fakeDocker{}, recs: []docker.BuildCacheRecord{
		{ID: "a", SizeBytes: 50, LastUsedAt: old},
		{ID: "s", SizeBytes: 90, Shared: true, LastUsedAt: old},
	}}
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, d.fakeDocker, 5, nil, &now, &removed)
	e.Docker = d

	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	items := stage(t, rep, StageBuildCache).Items
	var would, kept *Item
	for i := range items {
		switch items[i].Action {
		case ActionWouldRemove:
			would = &items[i]
		case ActionKept:
			kept = &items[i]
		}
	}
	if would == nil || would.SizeBytes != 50 || would.Name != "up to 1 cache records" {
		t.Fatalf("would-remove = %+v, want one record of 50 bytes", would)
	}
	if kept == nil || kept.SizeBytes != 90 || kept.Detail == "" {
		t.Fatalf("shared record = %+v, want kept with a reason", kept)
	}
}
