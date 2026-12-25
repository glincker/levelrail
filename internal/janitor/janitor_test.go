package janitor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeStore struct {
	policy     string
	runs       []store.JanitorRun
	quarantine map[string]store.JanitorQuarantine
	attempts   []store.PrunableAttempt
	deleted    []string
}

func (f *fakeStore) GetJanitorPolicy(context.Context) (string, bool, error) {
	return f.policy, f.policy != "", nil
}

func (f *fakeStore) SetJanitorPolicy(_ context.Context, body, _ string, _ time.Time) error {
	f.policy = body
	return nil
}

func (f *fakeStore) InsertJanitorRun(_ context.Context, r store.JanitorRun, _ int) error {
	f.runs = append(f.runs, r)
	return nil
}

func (f *fakeStore) ListJanitorRuns(context.Context, int) ([]store.JanitorRun, error) {
	return f.runs, nil
}

func (f *fakeStore) UpsertJanitorQuarantine(_ context.Context, q store.JanitorQuarantine) error {
	if _, ok := f.quarantine[q.Name]; !ok {
		f.quarantine[q.Name] = q
	}
	return nil
}

func (f *fakeStore) ListJanitorQuarantine(context.Context, string) ([]store.JanitorQuarantine, error) {
	var out []store.JanitorQuarantine
	for _, q := range f.quarantine {
		out = append(out, q)
	}
	return out, nil
}

func (f *fakeStore) DeleteJanitorQuarantine(_ context.Context, _, name string) error {
	delete(f.quarantine, name)
	return nil
}

func (f *fakeStore) ListPrunableDeployAttempts(context.Context, time.Time, int, int) ([]store.PrunableAttempt, error) {
	return f.attempts, nil
}

func (f *fakeStore) DeleteDeployAttempts(_ context.Context, ids []string) error {
	f.deleted = append(f.deleted, ids...)
	return nil
}

func (f *fakeStore) PurgeInactiveAPITokens(context.Context, store.TokenPurgeKind, time.Time, int, bool) (int, error) {
	return 0, nil
}

type fakeDocker struct {
	containersPruned, imagesPruned, cachePruned int
}

var ownedLabels = map[string]string{docker.ImageBuiltLabel: "me"}

func (d *fakeDocker) DiskUsage(context.Context) (docker.DiskUsage, error) {
	return docker.DiskUsage{ContainersReclaimableBytes: 100}, nil
}

func (d *fakeDocker) ListAllImages(context.Context) ([]docker.ImageRecord, error) {
	return []docker.ImageRecord{
		{ID: "sha256:aaaaaaaaaaaaaaaa", Labels: ownedLabels, Instance: "me", SizeBytes: 10},
		{ID: "sha256:bbbbbbbbbbbbbbbb", Tags: []string{"web:1"}, SizeBytes: 20},
	}, nil
}

func (d *fakeDocker) PruneContainers(context.Context, []string) (docker.PruneContainersResult, error) {
	d.containersPruned++
	return docker.PruneContainersResult{Removed: []string{"old"}, ReclaimedBytes: 5}, nil
}

func (d *fakeDocker) PruneDanglingImages(context.Context) (docker.PruneImagesResult, error) {
	d.imagesPruned++
	return docker.PruneImagesResult{Removed: []string{"sha256:aaaaaaaaaaaaaaaa"}, ReclaimedBytes: 10}, nil
}

func (d *fakeDocker) PruneAnonymousVolumes(context.Context) (docker.PruneVolumesResult, error) {
	return docker.PruneVolumesResult{}, nil
}

func (d *fakeDocker) BuildCacheRecords(context.Context) ([]docker.BuildCacheRecord, error) {
	old := time.Now().Add(-30 * 24 * time.Hour)
	return []docker.BuildCacheRecord{
		{ID: "a", SizeBytes: 50, LastUsedAt: old},
		{ID: "b", SizeBytes: 70, InUse: true, LastUsedAt: old},
	}, nil
}

func (d *fakeDocker) PruneBuildCacheOlderThan(context.Context, time.Duration) (docker.PruneBuildCacheResult, error) {
	d.cachePruned++
	return docker.PruneBuildCacheResult{Removed: []string{"a"}, ReclaimedBytes: 50}, nil
}

func newEngine(fs *fakeStore, d *fakeDocker, freePct int64, vols []docker.NamedVolume, now *time.Time, removed *[]string) *Engine {
	return New(Deps{
		Store: fs, Docker: d,
		DiskFree:          func(context.Context) (int64, int64, error) { return freePct, 100, nil },
		DesiredContainers: func(context.Context) ([]string, error) { return []string{"web"}, nil },
		OrphanVolumes:     func(context.Context) ([]docker.NamedVolume, error) { return vols, nil },
		RemoveVolume: func(_ context.Context, name string) error {
			*removed = append(*removed, name)
			return nil
		},
		Now: func() time.Time { return *now },
	})
}

func stage(t *testing.T, rep Report, s Stage) StageResult {
	t.Helper()
	for _, r := range rep.Stages {
		if r.Stage == s {
			return r
		}
	}
	t.Fatalf("stage %s missing", s)
	return StageResult{}
}

func TestDryRunRemovesNothing(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}, attempts: []store.PrunableAttempt{{ID: "x", ServiceName: "web"}}}
	d := &fakeDocker{}
	now := time.Now()
	var removed []string
	e := newEngine(fs, d, 5, []docker.NamedVolume{{Name: "scratch", SizeBytes: 9}}, &now, &removed)

	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Pressure {
		t.Error("5 percent free is below the 15 percent budget")
	}
	if d.containersPruned+d.imagesPruned+d.cachePruned != 0 || len(removed) != 0 || len(fs.deleted) != 0 || len(fs.quarantine) != 0 {
		t.Fatal("dry run changed state")
	}
	if got := stage(t, rep, StageImages).Items; len(got) != 1 || got[0].Action != ActionWouldRemove {
		t.Errorf("images preview = %+v, want only the dangling image", got)
	}
	if got := stage(t, rep, StageVolumes).Items; len(got) != 1 || got[0].Action != ActionWouldQuarantine {
		t.Errorf("volumes preview = %+v", got)
	}
}

func TestNoPressureSkipsSizeDrivenStages(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	d := &fakeDocker{}
	now := time.Now()
	var removed []string
	e := newEngine(fs, d, 80, nil, &now, &removed)
	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if d.containersPruned != 0 || d.imagesPruned != 0 {
		t.Error("containers and images must wait for disk pressure")
	}
	if stage(t, rep, StageContainers).Status != StatusSkipped {
		t.Error("containers stage should be skipped")
	}
	if _, err := e.Run(context.Background(), Options{Trigger: TriggerManual, Force: true}); err != nil {
		t.Fatal(err)
	}
	if d.containersPruned != 1 || d.imagesPruned != 1 {
		t.Error("force must run the size-driven stages")
	}
}

func TestVolumeQuarantineThenDelete(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	d := &fakeDocker{}
	now := time.Now()
	var removed []string
	vols := []docker.NamedVolume{
		{Name: "scratch", SizeBytes: 9},
		{Name: "db-main-data", SizeBytes: 99},
		{Name: "mounted", Mounted: true},
	}
	e := newEngine(fs, d, 80, vols, &now, &removed)
	ctx := context.Background()
	if err := SavePolicy(ctx, fs, func() Policy { p := DefaultPolicy(); p.DryRun = false; p.DeleteOrphanVolumes = true; return p }(), "t", now); err != nil {
		t.Fatal(err)
	}

	if _, err := e.Run(ctx, Options{Trigger: TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 || len(fs.quarantine) != 1 {
		t.Fatalf("first pass must only quarantine scratch: removed=%v quarantine=%v", removed, fs.quarantine)
	}

	now = now.Add(5 * 24 * time.Hour)
	if _, err := e.Run(ctx, Options{Trigger: TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 {
		t.Fatal("volume deleted inside its quarantine")
	}

	now = now.Add(20 * 24 * time.Hour)
	rep, err := e.Run(ctx, Options{Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "scratch" {
		t.Fatalf("removed = %v, want only scratch (never db-* or mounted)", removed)
	}
	if got := stage(t, rep, StageVolumes).ReclaimedBytes; got != 9 {
		t.Errorf("reclaimed = %d, want 9", got)
	}
}

func TestVolumeLeavesQuarantineWhenReclaimed(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{"back": {Kind: "volume", Name: "back", FirstSeen: time.Now()}}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, &fakeDocker{}, 80, nil, &now, &removed)
	if _, err := e.Run(context.Background(), Options{Trigger: TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(fs.quarantine) != 0 {
		t.Fatal("a volume that is referenced again must leave quarantine")
	}
}

func TestAttemptsDeleted(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}, attempts: []store.PrunableAttempt{{ID: "a1", ServiceName: "web"}, {ID: "a2", ServiceName: "web"}}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, &fakeDocker{}, 80, nil, &now, &removed)
	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if len(fs.deleted) != 2 {
		t.Fatalf("deleted = %v", fs.deleted)
	}
	if items := stage(t, rep, StageAttempts).Items; len(items) != 1 || items[0].Action != ActionRemoved {
		t.Errorf("items = %+v", items)
	}
	if len(fs.runs) != 1 {
		t.Errorf("manual runs are recorded, got %d", len(fs.runs))
	}
}

func TestPolicyValidate(t *testing.T) {
	cases := map[string]func(*Policy){
		"interval":   func(p *Policy) { p.IntervalMinutes = 1 },
		"budget":     func(p *Policy) { p.DiskFreeBudgetPercent = 0 },
		"quarantine": func(p *Policy) { p.VolumeQuarantineDays = 0 },
		"keep":       func(p *Policy) { p.AttemptKeepPerApp = 0 },
		"stage":      func(p *Policy) { p.DisabledStages = []Stage{"nope"} },
	}
	for name, mutate := range cases {
		p := DefaultPolicy()
		mutate(&p)
		if p.Validate() == nil {
			t.Errorf("%s: want a validation error", name)
		}
	}
	if err := DefaultPolicy().Validate(); err != nil {
		t.Errorf("default policy invalid: %v", err)
	}
}

func TestDefaultPolicyActsButKeepsVolumes(t *testing.T) {
	p := DefaultPolicy()
	if p.DryRun {
		t.Error("default policy should remove unused data on safe stages")
	}
	if p.DeleteOrphanVolumes {
		t.Error("default policy must not delete orphaned volumes")
	}
}

func TestDisabledStageIsSkipped(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}, attempts: []store.PrunableAttempt{{ID: "a1", ServiceName: "web"}}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, &fakeDocker{}, 80, nil, &now, &removed)
	p := DefaultPolicy()
	p.DisabledStages = []Stage{StageAttempts}
	if err := SavePolicy(context.Background(), fs, p, "t", now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(context.Background(), Options{Trigger: TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(fs.deleted) != 0 {
		t.Fatal("disabled stage ran")
	}
}

type engineSplitDocker struct{ *fakeDocker }

func (d engineSplitDocker) BuildCacheRecords(context.Context) ([]docker.BuildCacheRecord, error) {
	recent := time.Now().Add(-2 * time.Hour)
	return []docker.BuildCacheRecord{
		{ID: "bk", SizeBytes: 10, LastUsedAt: recent},
		{ID: "bh", Engine: "buildah", SizeBytes: 5 << 20, LastUsedAt: recent},
	}, nil
}

func TestBuildahBytesStayOutOfTheBuildKitBudget(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, &fakeDocker{}, 90, nil, &now, &removed)
	e.Docker = engineSplitDocker{&fakeDocker{}}
	pol := DefaultPolicy()
	pol.BuildCacheBudgetMB = 1
	pol.BuildCacheMaxAgeHours = 24 * 30
	if err := SavePolicy(context.Background(), fs, pol, "t", now); err != nil {
		t.Fatal(err)
	}
	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := stage(t, rep, StageBuildCache).Items; len(got) != 0 {
		t.Fatalf("buildah bytes must not push BuildKit over budget, got %+v", got)
	}
}

type keepDocker struct {
	*fakeDocker
	recs    []docker.ImageRecord
	removed []string
}

func (d *keepDocker) ListAllImages(context.Context) ([]docker.ImageRecord, error) { return d.recs, nil }

func (d *keepDocker) RemoveImage(_ context.Context, id string) error {
	d.removed = append(d.removed, id)
	return nil
}

func TestKeepImagesSurvivePressurePass(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	pol := DefaultPolicy()
	pol.KeepImages = []string{"registry.example/keep@*", "sha256:cccc*"}
	if err := SavePolicy(context.Background(), fs, pol, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	kd := &keepDocker{fakeDocker: &fakeDocker{}, recs: []docker.ImageRecord{
		{ID: "sha256:aaaaaaaaaaaaaaaa", Labels: ownedLabels, Instance: "me", SizeBytes: 10, RepoDigests: []string{"registry.example/keep@sha256:1"}},
		{ID: "sha256:cccccccccccccccc", Labels: ownedLabels, Instance: "me", SizeBytes: 20},
		{ID: "sha256:dddddddddddddddd", Labels: ownedLabels, Instance: "me", SizeBytes: 30},
		{ID: "sha256:eeeeeeeeeeeeeeee", Labels: ownedLabels, Instance: "me", SizeBytes: 40, Containers: 1},
		{ID: "sha256:ffffffffffffffff", Labels: ownedLabels, Instance: "me", SizeBytes: 50, Tags: []string{"web:1"}},
	}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, kd.fakeDocker, 5, nil, &now, &removed)
	e.Docker = kd
	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual, Stages: []Stage{StageImages}})
	if err != nil {
		t.Fatal(err)
	}
	if len(kd.removed) != 1 || kd.removed[0] != "sha256:dddddddddddddddd" {
		t.Fatalf("removed = %v, want only the unused unmatched image", kd.removed)
	}
	if kd.imagesPruned != 0 {
		t.Error("blanket dangling prune must not run when a keep list exists")
	}
	if got := stage(t, rep, StageImages).ReclaimedBytes; got != 30 {
		t.Errorf("reclaimed = %d, want 30", got)
	}
}

func TestKeepImagesValidate(t *testing.T) {
	p := DefaultPolicy()
	p.KeepImages = []string{"[bad"}
	if p.Validate() == nil {
		t.Error("malformed glob must be rejected")
	}
	p.KeepImages = []string{""}
	if p.Validate() == nil {
		t.Error("empty pattern must be rejected")
	}
}

func TestAutoReclaimStagesNeverTouchVolumesAndStandDownWhenBusy(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	d := &fakeDocker{}
	now := time.Now()
	var removed []string
	vols := []docker.NamedVolume{{Name: "orphan"}}
	e := newEngine(fs, d, 5, vols, &now, &removed)
	if _, err := e.Run(context.Background(), Options{Trigger: TriggerAutoReclaim, Force: true, Stages: []Stage{StageImages, StageBuildCache}}); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 || d.containersPruned != 0 {
		t.Fatalf("volumes removed=%v containers pruned=%d, want none", removed, d.containersPruned)
	}
	if d.imagesPruned != 1 || d.cachePruned != 1 {
		t.Fatalf("images=%d cache=%d, want 1 each", d.imagesPruned, d.cachePruned)
	}
	e.mu.Lock()
	_, err := e.Run(context.Background(), Options{Trigger: TriggerAutoReclaim, Force: true})
	e.mu.Unlock()
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy while another pass holds the engine", err)
	}
}

func TestStoppedAppImagesSurviveCleanup(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	kd := &keepDocker{fakeDocker: &fakeDocker{}, recs: []docker.ImageRecord{
		{ID: "sha256:aaaaaaaaaaaaaaaa", Labels: ownedLabels, Instance: "me", SizeBytes: 10, RepoDigests: []string{"registry.example/app@sha256:1"}},
		{ID: "sha256:dddddddddddddddd", Labels: ownedLabels, Instance: "me", SizeBytes: 30},
	}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, kd.fakeDocker, 5, nil, &now, &removed)
	e.Docker = kd
	e.ProtectedImages = func(context.Context) ([]string, error) {
		return []string{"docker.example/app:2@sha256:1"}, nil
	}
	if _, err := e.Run(context.Background(), Options{Trigger: TriggerManual, Stages: []Stage{StageImages}}); err != nil {
		t.Fatal(err)
	}
	if len(kd.removed) != 1 || kd.removed[0] != "sha256:dddddddddddddddd" || kd.imagesPruned != 0 {
		t.Fatalf("removed = %v pruned = %d, want only the unprotected image", kd.removed, kd.imagesPruned)
	}
}

// After a restore the database may not know what it would delete, so only caches and old rows go.
func TestHeldSkipsContainersImagesAndVolumes(t *testing.T) {
	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}, attempts: []store.PrunableAttempt{{ID: "x", ServiceName: "web"}}}
	d := &fakeDocker{}
	now := time.Now()
	var removed []string
	e := newEngine(fs, d, 5, []docker.NamedVolume{{Name: "scratch", SizeBytes: 9}}, &now, &removed)
	why := "a restore waits"
	e.Held = func(context.Context) string { return why }

	rep, err := e.Run(context.Background(), Options{Trigger: TriggerScheduled})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []Stage{StageContainers, StageImages, StageVolumes} {
		if got := stage(t, rep, s); got.Status != StatusSkipped || got.Reason != why {
			t.Errorf("%s = %+v, want skipped with the reason", s, got)
		}
	}
	if d.containersPruned+d.imagesPruned != 0 || len(removed) != 0 || len(fs.quarantine) != 0 {
		t.Fatal("something was removed or quarantined while held")
	}
	if d.cachePruned != 1 || len(fs.deleted) != 1 {
		t.Errorf("cache = %d, attempts = %v, want both cleaned as always", d.cachePruned, fs.deleted)
	}

	why = ""
	if _, err := e.Run(context.Background(), Options{Trigger: TriggerScheduled}); err != nil {
		t.Fatal(err)
	}
	if d.containersPruned != 1 || d.imagesPruned != 1 {
		t.Error("low disk is not cleaned up again after the hold ended")
	}
}
