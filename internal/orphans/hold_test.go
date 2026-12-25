package orphans

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

type holdFixture struct {
	*Reaper
	rt   *fakeRuntime
	dir  string
	now  time.Time
	gone string
}

// newHoldFixture has one app this database knows and one container it does not.
func newHoldFixture(t *testing.T) *holdFixture {
	t.Helper()
	db := storetest.Open(t)
	seedService(t, db, "web")
	f := &holdFixture{dir: t.TempDir(), now: time.Now().UTC(), gone: application.ContainerName("newer", "img:v1", "")}
	f.rt = &fakeRuntime{containers: []docker.ContainerState{ours(f.gone)}}
	f.Reaper = newReaper(t, db, f.rt, nil, &f.now, DefaultConfig())
	f.Hold = NewHoldStore(f.dir)
	return f
}

func (f *holdFixture) open(t *testing.T, backupAt *time.Time) func() error {
	t.Helper()
	undo, err := OpenHold(f.dir, HoldKindRestore, backupAt, f.now)
	if err != nil {
		t.Fatal(err)
	}
	return undo
}

// passes runs two real passes with more than the grace period in between.
func (f *holdFixture) passes(t *testing.T) Report {
	t.Helper()
	var rep Report
	for range 2 {
		var err error
		if rep, err = f.Reap(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(time.Hour)
	}
	return rep
}

func (f *holdFixture) ref() ReviewRef { return ReviewRef{Name: f.gone, ContainerID: "id-" + f.gone} }

func TestHold_NoRestoreCleansUpAsBefore(t *testing.T) {
	f := newHoldFixture(t)
	rep := f.passes(t)
	if !slices.Equal(f.rt.removed, []string{"id-" + f.gone}) {
		t.Fatalf("removed = %v, want the leftover gone without a restore", f.rt.removed)
	}
	if rep.Halted != "" || rep.AfterRestore != HoldNone {
		t.Fatalf("report = %+v, want no hold", rep)
	}
	if _, err := f.Keep(context.Background(), []ReviewRef{f.ref()}, "ana"); !errors.Is(err, ErrNoHold) {
		t.Fatalf("keep without a restore = %v, want ErrNoHold", err)
	}
}

func TestHold_OpenOrUnreadableRemovesNothing(t *testing.T) {
	tests := map[string]struct {
		setup func(t *testing.T, f *holdFixture)
		want  HoldState
	}{
		"open": {func(t *testing.T, f *holdFixture) { f.open(t, nil) }, HoldOpen},
		"torn file": {func(t *testing.T, f *holdFixture) {
			if err := os.WriteFile(filepath.Join(f.dir, HoldFilename), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, HoldUnreadable},
		"empty object": {func(t *testing.T, f *holdFixture) {
			if err := os.WriteFile(filepath.Join(f.dir, HoldFilename), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, HoldUnreadable},
		"not a file": {func(t *testing.T, f *holdFixture) {
			if err := os.Mkdir(filepath.Join(f.dir, HoldFilename), 0o750); err != nil {
				t.Fatal(err)
			}
		}, HoldUnreadable},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			f := newHoldFixture(t)
			tc.setup(t, f)
			rep := f.passes(t)
			if len(f.rt.removed) != 0 {
				t.Fatalf("removed = %v while nobody decided", f.rt.removed)
			}
			if rep.Halted == "" || rep.AfterRestore != tc.want {
				t.Fatalf("halted = %q, state = %q, want a reason and %q", rep.Halted, rep.AfterRestore, tc.want)
			}
		})
	}
}

// A sighting recorded before the restore must not make a container due the moment the review closes.
func TestHold_CloseRestartsGraceThenCleansUpAgain(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	kept := application.ContainerName("kept", "img:v1", "")
	f.rt.containers = []docker.ContainerState{ours(kept)}
	f.open(t, nil)
	f.passes(t)

	rev, err := f.Review(ctx)
	if err != nil || rev.Undecided != 1 || rev.Items[0].App != "kept" || !rev.Items[0].Main {
		t.Fatalf("review = %+v, %v, want the one unknown app", rev, err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); !errors.Is(err, ErrReviewUndecided) {
		t.Fatalf("finish with an undecided container = %v", err)
	}
	if _, err := f.Keep(ctx, []ReviewRef{{Name: kept, ContainerID: "id-" + kept}}, "ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); !errors.Is(err, ErrReviewChanged) {
		t.Fatalf("finish with an old list = %v, want ErrReviewChanged", err)
	}
	if rev, err = f.Review(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); err != nil {
		t.Fatal(err)
	}

	// A leftover that appears after the review is cleaned up as always, the kept one never.
	f.rt.containers = append(f.rt.containers, ours(f.gone))
	if _, err := f.Reap(ctx, false); err != nil || len(f.rt.removed) != 0 {
		t.Fatalf("removed = %v, %v before the grace period", f.rt.removed, err)
	}
	f.now = f.now.Add(time.Hour)
	f.passes(t)
	if !slices.Contains(f.rt.removed, "id-"+f.gone) || slices.Contains(f.rt.removed, "id-"+kept) {
		t.Fatalf("removed = %v, want only %s", f.rt.removed, f.gone)
	}
}

func TestHold_ClosedReviewDoesNotCoverServersItNeverListed(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.rt.containers = nil
	f.open(t, nil)
	rev, err := f.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); err != nil {
		t.Fatal(err)
	}

	late := &fakeRuntime{containers: []docker.ContainerState{ours(f.gone)}}
	late.containers[0].Created = f.now.Add(-48 * time.Hour)
	f.NodeIDs = func(context.Context) ([]string, error) { return []string{"", "late"}, nil }
	f.Resolve = func(id string) (docker.Runtime, error) {
		if id == "late" {
			return late, nil
		}
		return f.rt, nil
	}
	f.passes(t)
	if len(late.removed) != 0 {
		t.Fatalf("removed = %v from a server nobody reviewed", late.removed)
	}
	if f.AskNow(ctx).Held == "" {
		t.Fatal("not held although a late server reopened the review")
	}
	if rev, err = f.Review(ctx); err != nil || rev.State != HoldOpen || rev.Undecided != 1 {
		t.Fatalf("review = %+v, %v, want it open again", rev, err)
	}
}

// brokenVolumes cannot list, like a Docker daemon that is busy.
type brokenVolumes struct{ fakeVolumes }

func (*brokenVolumes) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) {
	return nil, errors.New("daemon busy at /var/run/secret-path")
}

func TestHold_FinishRefusedWhenVolumesAreNotListed(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.rt.containers = nil
	f.open(t, nil)
	f.Volumes = &brokenVolumes{}
	rep, err := f.Scan(ctx)
	if err != nil || rep.VolumesError == "" || strings.Contains(rep.VolumesError, "secret-path") {
		t.Fatalf("volumes error = %q, %v, want one without details", rep.VolumesError, err)
	}
	rev, err := f.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); !errors.Is(err, ErrReviewVolumes) {
		t.Fatalf("finish = %v, want ErrReviewVolumes", err)
	}
	if f.Ask().Held == "" {
		t.Fatal("the review closed anyway")
	}
}

func TestHold_KeptContainerCreatedAgainStaysKept(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.open(t, nil)
	if _, err := f.Keep(ctx, []ReviewRef{f.ref()}, "ana"); err != nil {
		t.Fatal(err)
	}
	rev, err := f.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); err != nil {
		t.Fatal(err)
	}
	f.rt.containers[0].ID = "a-new-id"
	f.passes(t)
	f.passes(t)
	if len(f.rt.removed) != 0 {
		t.Fatalf("removed = %v, want the kept name left alone", f.rt.removed)
	}
	if ask := f.Ask(); ask.Held != "" || !slices.Equal(ask.Kept(KindContainer), []string{f.gone}) {
		t.Fatalf("answer = %+v, want not held and the kept name", ask)
	}
	// Removing it on purpose ends the decision.
	if _, err := f.RemoveReviewed(ctx, ReviewRef{Name: f.gone, ContainerID: "a-new-id"}); err != nil {
		t.Fatal(err)
	}
	if got := f.Ask().Kept(KindContainer); len(got) != 0 {
		t.Fatalf("kept = %v after the container was removed", got)
	}
}

func TestAsk(t *testing.T) {
	ctx := context.Background()
	var none *Reaper
	if none.Held() != "" || none.AskNow(ctx).Held != "" {
		t.Fatal("a control plane without a reaper holds something")
	}
	f := newHoldFixture(t)
	if f.AskNow(ctx).Held != "" {
		t.Fatal("held without a restore")
	}
	if err := os.WriteFile(filepath.Join(f.dir, HoldFilename), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if why := f.Held(); why == "" || strings.Contains(why, f.dir) {
		t.Fatalf("held = %q, want a reason without the path", why)
	}
}

func TestHold_FinishRefusedWhileAServerIsSilent(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.rt.containers = nil
	f.open(t, nil)
	f.NodeIDs = func(context.Context) ([]string, error) { return []string{"", "down"}, nil }
	f.Resolve = func(id string) (docker.Runtime, error) {
		if id == "down" {
			return nil, errors.New("not connected")
		}
		return f.rt, nil
	}
	rev, err := f.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); !errors.Is(err, ErrReviewUnreachable) {
		t.Fatalf("finish = %v, want ErrReviewUnreachable", err)
	}
}

func TestHold_RemoveReviewedNeedsTheListedContainer(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.open(t, nil)
	stale := f.ref()
	stale.ContainerID = "another-id"
	if _, err := f.RemoveReviewed(ctx, stale); !errors.Is(err, ErrNotInReview) || len(f.rt.removed) != 0 {
		t.Fatalf("stale id: err = %v, removed = %v", err, f.rt.removed)
	}
	web := ReviewRef{Name: application.ContainerName("web", "img:v1", ""), ContainerID: "id-web"}
	if _, err := f.RemoveReviewed(ctx, web); !errors.Is(err, ErrNotInReview) || len(f.rt.removed) != 0 {
		t.Fatalf("known app: err = %v, removed = %v", err, f.rt.removed)
	}
	if _, err := f.RemoveReviewed(ctx, f.ref()); err != nil || !slices.Equal(f.rt.removed, []string{"id-" + f.gone}) {
		t.Fatalf("listed: err = %v, removed = %v", err, f.rt.removed)
	}
}

func TestOpenHold_SecondRestoreKeepsTheOlderTimeAndUndoPutsItBack(t *testing.T) {
	f := newHoldFixture(t)
	older, newer := f.now.Add(-48*time.Hour), f.now.Add(-time.Hour)
	first := f.open(t, &older)
	second := f.open(t, &newer)
	h, err := f.Hold.Read()
	if err != nil || h.BackupAt == nil || !h.BackupAt.Equal(older) {
		t.Fatalf("hold = %+v, %v, want the older backup time", h, err)
	}
	if err := second(); err != nil {
		t.Fatal(err)
	}
	if state := f.loadHold().state(); state != HoldOpen {
		t.Fatalf("state = %q after undoing the second restore, want the first one open", state)
	}
	if err := first(); err != nil {
		t.Fatal(err)
	}
	if state := f.loadHold().state(); state != HoldNone {
		t.Fatalf("state = %q, want none", state)
	}
}

func TestAsk_ClosedReviewIsHeldUntilTheFirstScan(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.rt.containers = nil
	f.open(t, nil)
	rev, err := f.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []Mode{ModeOn, ModeOff} {
		cfg := f.Config
		cfg.Mode = mode
		started := newReaper(t, f.Store.(*store.DB), f.rt, nil, &f.now, cfg)
		started.Hold = NewHoldStore(f.dir)
		if started.Held() == "" {
			t.Fatalf("mode %s: not held before a scan", mode)
		}
		if _, err := NewController(started).Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if why := started.Held(); why != "" {
			t.Fatalf("mode %s: held = %q after the first scan", mode, why)
		}
	}
	started := newReaper(t, f.Store.(*store.DB), f.rt, nil, &f.now, f.Config)
	started.Hold = NewHoldStore(f.dir)
	if why := started.HeldOnStart(ctx); why != "" {
		t.Fatalf("held on start = %q, want it to scan by itself", why)
	}
}

func TestCheckNewName(t *testing.T) {
	ctx := context.Background()
	f := newHoldFixture(t)
	f.rt.containers = append(f.rt.containers, ours("db-orders"))
	f.Volumes = &fakeVolumes{vols: []docker.NamedVolume{{Name: "app-files-data"}, {Name: "db-stock-data"}}}
	const app, database, volume = store.NameKindApp, store.NameKindDatabase, store.NameKindVolume
	check := func(when string, want bool, names map[string]store.NameKind) {
		t.Helper()
		for name, kind := range names {
			if err := f.CheckNewName(ctx, name, kind); errors.Is(err, store.ErrNameTaken) != want {
				t.Errorf("%s: %s %s = %v, want refused %t", when, kind, name, err, want)
			}
		}
	}
	held := map[string]store.NameKind{"newer": app, "files": app, "orders": database, "stock": database, "app-files-data": volume}
	free := map[string]store.NameKind{"fresh": app, "file": app, "newer": database, "order": database, "app-files-dat": volume, "app-files-data-2": volume}

	check("no restore", false, held)
	if f.seen.Load() != nil {
		t.Error("a scan ran without a restore")
	}
	f.open(t, nil)
	lost := f.NodeIDs
	scans := 0
	f.NodeIDs = func(context.Context) ([]string, error) { scans++; return nil, errors.New("no database") }
	check("no scan yet", true, free)
	if scans != 1 {
		t.Errorf("%d scans for a row of refused names, want 1", scans)
	}
	if f.seen.Load().scanned() {
		t.Error("a failed scan counts as a finished one")
	}
	f.NodeIDs = lost
	f.now = f.now.Add(time.Minute)
	listed := f.Volumes
	f.Volumes = &brokenVolumes{}
	if err := f.CheckNewName(ctx, "fresh", app); !errors.Is(err, store.ErrNameNotChecked) || !errors.Is(err, docker.ErrDaemonUnresponsive) {
		t.Errorf("volumes not listed = %v, want it to name Docker", err)
	}
	f.Volumes = listed
	f.now = f.now.Add(time.Minute)
	check("open", true, held)
	check("open", false, free)

	rev, err := f.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	refs := make([]ReviewRef, 0, len(rev.Items))
	for _, it := range rev.Items {
		refs = append(refs, ReviewRef{Name: it.Name, ContainerID: it.ContainerID})
	}
	if _, err := f.Keep(ctx, refs, "ana"); err != nil {
		t.Fatal(err)
	}
	if rev, err = f.Review(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finish(ctx, rev.ReviewID, "ana"); err != nil {
		t.Fatal(err)
	}
	check("kept", true, held)
	check("closed", false, free)
}
