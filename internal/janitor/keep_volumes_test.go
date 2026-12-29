package janitor

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestKeptVolumeSurvivesQuarantineAndDelete(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, &fakeDocker{}, 80, []docker.NamedVolume{{Name: "media-photos"}, {Name: "scratch"}}, &now, &removed)
	ctx := context.Background()
	p := DefaultPolicy()
	p.DryRun, p.DeleteOrphanVolumes, p.KeepVolumes = false, true, []string{"media-*"}
	if err := SavePolicy(ctx, fs, p, "t", now); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.Run(ctx, Options{Trigger: TriggerManual}); err != nil {
			t.Fatal(err)
		}
		now = now.Add(30 * 24 * time.Hour)
	}
	if len(removed) != 1 || removed[0] != "scratch" {
		t.Fatalf("removed = %v, want only scratch", removed)
	}
}

func TestBadKeepPatternKeeps(t *testing.T) {
	if !keepMatches([]string{"["}, "anything") {
		t.Fatal("an unreadable pattern must keep")
	}
	p := DefaultPolicy()
	p.KeepVolumes = []string{"["}
	if p.Validate() == nil {
		t.Fatal("a bad pattern must not be saved")
	}
}

func TestAnonymousPruneHeldBackByKeptName(t *testing.T) {
	d, _, _ := runAnon(t, func(p *Policy) {
		p.DeleteOrphanVolumes, p.KeepVolumes = true, []string{"aaaa"}
	}, Options{Trigger: TriggerManual, Force: true})
	if d.pruned != 0 {
		t.Fatal("pruned although a kept volume would go with it")
	}
}
