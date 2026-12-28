package rehydrate

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeGate struct{ held, released []string }

func (g *fakeGate) Dependencies(context.Context) (map[string][]string, error) {
	return map[string][]string{"api": {"bad"}}, nil
}
func (g *fakeGate) Stopped(context.Context, string) (bool, error) { return false, nil }
func (g *fakeGate) Hold(_ context.Context, app string) error {
	g.held = append(g.held, app)
	return nil
}
func (g *fakeGate) Release(_ context.Context, app string) error {
	g.released = append(g.released, app)
	return nil
}

func TestServiceRun_AppStaysStoppedUntilItsDataIsIn(t *testing.T) {
	inv := testInventory()
	inv.dbs = []Database{{Name: "bad", Engine: "postgres"}}
	inv.backups = append(inv.backups, Backup{ID: "b9", Kind: KindDatabase, Database: "bad", Succeeded: true, FinishedAt: testNow.Add(-time.Hour)})
	gate := &fakeGate{}
	svc := &Service{Inventory: inv, Restorer: &fakeRestorer{failFor: "bad"}, Apps: gate, Config: Config{MaxBackupAge: 7 * 24 * time.Hour, Concurrency: 1}, Now: func() time.Time { return testNow }}
	if _, err := svc.Start(context.Background(), PlanOptions{}); err != nil {
		t.Fatal(err)
	}
	rep := waitSettled(t, svc)
	if len(gate.held) != 2 || len(gate.released) != 1 || gate.released[0] != "web" {
		t.Fatalf("held = %v released = %v, want api kept stopped", gate.held, gate.released)
	}
	if h := stillHeld(rep); len(h) != 1 || h[0].App != "api" || h[0].Reason != "waiting for database/bad" {
		t.Fatalf("still held = %+v", h)
	}

	// Skipping the failed row lets the app start.
	if _, err := svc.Start(context.Background(), PlanOptions{OnlyFailed: true, Skip: []string{"database/bad"}}); err != nil {
		t.Fatal(err)
	}
	if h := stillHeld(waitSettled(t, svc)); len(h) != 0 {
		t.Fatalf("still held after skip = %+v", h)
	}
}

// memRuns keeps the last saved run, like the database does across a restart.
type memRuns struct {
	mu   sync.Mutex
	row  store.RehydrateRun
	fail bool
}

func (m *memRuns) SaveRehydrateRun(_ context.Context, r store.RehydrateRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("disk full")
	}
	m.row = r
	return nil
}

func (m *memRuns) LatestRehydrateRun(context.Context) (store.RehydrateRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.row.ID == "" {
		return store.RehydrateRun{}, store.ErrRehydrateRunNotFound
	}
	return m.row, nil
}

// volumeRestorer restores volumes until block is closed and finds files in every volume.
type volumeRestorer struct {
	block   chan struct{}
	started chan string
}

func (v *volumeRestorer) RestoreDatabase(context.Context, Database, string) (string, error) {
	return "", errors.New("no database expected")
}

func (v *volumeRestorer) RestoreVolume(_ context.Context, vol Volume, _ string) (string, error) {
	v.started <- vol.Name
	<-v.block
	return "rst", nil
}

func (v *volumeRestorer) HasData(context.Context, Volume) (bool, error) { return true, nil }

func twoVolumes() fakeInventory {
	inv := fakeInventory{}
	for _, name := range []string{"one", "two"} {
		inv.vols = append(inv.vols, Volume{App: "web", Name: name})
		inv.backups = append(inv.backups, Backup{ID: "b-" + name, Kind: KindVolume, App: "web", Volume: name, Succeeded: true, FinishedAt: testNow.Add(-time.Hour)})
	}
	return inv
}

func volumeService(runs *memRuns, blocked bool) (*Service, *volumeRestorer) {
	r := &volumeRestorer{block: make(chan struct{}), started: make(chan string, 4)}
	if !blocked {
		close(r.block)
	}
	return &Service{Inventory: twoVolumes(), Restorer: r, Store: runs, Config: Config{Concurrency: 1}, Now: func() time.Time { return testNow }}, r
}

func TestCancelSurvivesARestart(t *testing.T) {
	ctx := context.Background()
	runs := &memRuns{}
	first, r := volumeService(runs, true)
	defer close(r.block)
	if _, err := first.Start(ctx, PlanOptions{Overwrite: []string{OverwriteAll}}); err != nil {
		t.Fatal(err)
	}
	<-r.started
	if ok, err := first.Cancel(ctx); err != nil || !ok {
		t.Fatalf("cancel = %v, %v", ok, err)
	}

	// The process dies here; the next one only has what was saved.
	dead := &memRuns{row: runs.row}
	second, r2 := volumeService(dead, false)
	if err := second.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	rep, ok, err := second.Report(ctx)
	if err != nil || !ok || rep.State == StateRunning || rep.FinishedAt == nil {
		t.Fatalf("report = %+v, %v, %v", rep, ok, err)
	}
	if len(r2.started) != 0 || rep.Items[0].Status != StatusFailed || rep.Items[1].Reason != ReasonCanceled {
		t.Fatalf("resumed %d restores, items = %+v", len(r2.started), rep.Items)
	}

	// Asking again on purpose clears the cancel.
	if _, err := second.Start(ctx, PlanOptions{OnlyFailed: true, Overwrite: []string{OverwriteAll}}); err != nil {
		t.Fatal(err)
	}
	if rep := waitSettled(t, second); rep.Summary.Succeeded != 2 {
		t.Fatalf("retry = %+v", rep.Items)
	}
}

func TestCancelReportsAFailedSave(t *testing.T) {
	runs := &memRuns{}
	svc, r := volumeService(runs, true)
	defer close(r.block)
	if _, err := svc.Start(context.Background(), PlanOptions{Overwrite: []string{OverwriteAll}}); err != nil {
		t.Fatal(err)
	}
	<-r.started
	runs.mu.Lock()
	runs.fail = true
	runs.mu.Unlock()
	if ok, err := svc.Cancel(context.Background()); err == nil || !ok {
		t.Fatalf("cancel = %v, %v, want the save error", ok, err)
	}
}

// interruptedRun is a saved run whose first volume was being written and whose second never started.
func interruptedRun(t *testing.T) *memRuns {
	t.Helper()
	at := testNow.Add(-time.Minute)
	raw, err := json.Marshal(Report{ID: "rh_1", Mode: ModeRun, State: StateRunning, GeneratedAt: at, Items: []Item{
		{ID: "volume/web/one", Kind: KindVolume, App: "web", Volume: "one", Status: StatusRunning, StartedAt: &at},
		{ID: "volume/web/two", Kind: KindVolume, App: "web", Volume: "two", Status: StatusPlanned},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return &memRuns{row: store.RehydrateRun{ID: "rh_1", State: StateRunning, Report: string(raw)}}
}

func TestResumeKeepsFilesOfAVolumeItNeverStarted(t *testing.T) {
	svc, r := volumeService(interruptedRun(t), false)
	if err := svc.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	rep := waitSettled(t, svc)
	if rep.Items[0].Status != StatusSucceeded || rep.Items[1].Reason != ReasonHasData {
		t.Fatalf("items = %+v", rep.Items)
	}
	if got := <-r.started; got != "one" || len(r.started) != 0 {
		t.Fatalf("restored %q and %d more", got, len(r.started))
	}
}

// A partial volume that a retry could not get to again is still partial on the retry after that.
func TestPartialVolumeStaysRetryable(t *testing.T) {
	svc, _ := volumeService(interruptedRun(t), false)
	prev, _, err := svc.Report(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	prev.Items[0].Status, prev.Items[0].Reason = StatusBlocked, ReasonLowDisk
	rep := Report{Items: []Item{{ID: "volume/web/one", Kind: KindVolume, App: "web", Volume: "one", Status: StatusPlanned}}}
	svc.applySafety(context.Background(), &rep, PlanOptions{}, prev)
	if rep.Items[0].Status != StatusPlanned || rep.Items[0].StartedAt == nil {
		t.Fatalf("item = %+v", rep.Items[0])
	}
}

func TestResumeLeavesAReportFromBeforeARestoreAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		at      time.Time
		err     error
		started bool
	}{
		"marker newer":      {at: testNow},
		"marker unreadable": {err: errors.New("unknown format")},
		"marker older":      {at: testNow.Add(-time.Hour), started: true},
		"no marker":         {started: true},
	} {
		t.Run(name, func(t *testing.T) {
			runs := interruptedRun(t)
			svc, r := volumeService(runs, false)
			svc.RestoredAt = func() (time.Time, error) { return tc.at, tc.err }
			if err := svc.Resume(context.Background()); !errors.Is(err, tc.err) {
				t.Fatalf("resume = %v", err)
			}
			if tc.started {
				waitSettled(t, svc)
			}
			if got := len(r.started) > 0; got != tc.started {
				t.Fatalf("restored = %v, want %v", got, tc.started)
			}
		})
	}
}
