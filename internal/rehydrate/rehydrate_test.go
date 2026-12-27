package rehydrate

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeInventory struct {
	dbs     []Database
	vols    []Volume
	backups []Backup
}

func (f fakeInventory) Databases(context.Context) ([]Database, error) { return f.dbs, nil }
func (f fakeInventory) Volumes(context.Context) ([]Volume, error)     { return f.vols, nil }
func (f fakeInventory) Backups(context.Context) ([]Backup, error)     { return f.backups, nil }

type fakeRestorer struct {
	calls   atomic.Int32
	failFor string
	// gate, when set, holds every restore until it is closed.
	gate chan struct{}
}

func (f *fakeRestorer) wait() {
	if f.gate != nil {
		<-f.gate
	}
}

func (f *fakeRestorer) RestoreDatabase(_ context.Context, d Database, _ string) (string, error) {
	f.wait()
	f.calls.Add(1)
	if d.Name == f.failFor {
		return "rsh_x", errors.New("boom")
	}
	return "rsh_" + d.Name, nil
}

func (f *fakeRestorer) RestoreVolume(_ context.Context, v Volume, _ string) (string, error) {
	f.wait()
	f.calls.Add(1)
	return "rsh_" + v.Name, nil
}

var testNow = time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)

func testInventory() fakeInventory {
	return fakeInventory{
		dbs:  []Database{{Name: "main", Engine: "postgres"}, {Name: "old", Engine: "postgres"}, {Name: "none", Engine: "postgres"}, {Name: "cache", Engine: "memcached", Stateless: true}},
		vols: []Volume{{App: "web", Name: "uploads"}},
		backups: []Backup{
			{ID: "b1", Kind: KindDatabase, Database: "main", Succeeded: true, FinishedAt: testNow.Add(-2 * time.Hour)},
			{ID: "b2", Kind: KindDatabase, Database: "main", Succeeded: true, FinishedAt: testNow.Add(-26 * time.Hour)},
			{ID: "b3", Kind: KindDatabase, Database: "main", Succeeded: false, FinishedAt: testNow.Add(-time.Hour)},
			{ID: "b4", Kind: KindDatabase, Database: "old", Succeeded: true, FinishedAt: testNow.Add(-30 * 24 * time.Hour)},
			{ID: "b5", Kind: KindVolume, App: "web", Volume: "uploads", Succeeded: true, FinishedAt: testNow.Add(-time.Hour)},
		},
	}
}

func TestBuildPlan_PicksLatestUsableAndBlocksStale(t *testing.T) {
	cfg := Config{MaxBackupAge: 7 * 24 * time.Hour, Concurrency: 2}
	rep, err := BuildPlan(context.Background(), testInventory(), cfg, PlanOptions{}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range rep.Items {
		got[it.ID] = it
	}
	if it := got["database/main"]; it.Status != StatusPlanned || it.Backup.ID != "b1" {
		t.Fatalf("main = %+v, want planned from b1 (newest succeeded)", it)
	}
	if it := got["database/old"]; it.Status != StatusBlocked || it.Reason != ReasonBackupTooOld {
		t.Fatalf("old = %+v, want blocked too old", it)
	}
	if it := got["database/none"]; it.Status != StatusBlocked || it.Reason != ReasonNoBackup {
		t.Fatalf("none = %+v, want blocked no backup", it)
	}
	if it := got["database/cache"]; it.Status != StatusSkipped {
		t.Fatalf("cache = %+v, want skipped", it)
	}
	if it := got["volume/web/uploads"]; it.Status != StatusPlanned || it.Backup.ID != "b5" {
		t.Fatalf("volume = %+v, want planned from b5", it)
	}
	if rep.Summary.Restorable != 2 || rep.Summary.Blocked != 2 || rep.Summary.Skipped != 1 {
		t.Fatalf("summary = %+v", rep.Summary)
	}
	if rep.Summary.WorstBackupAgeSeconds != int64(2*time.Hour/time.Second) {
		t.Fatalf("worst age = %d", rep.Summary.WorstBackupAgeSeconds)
	}
}

func TestBuildPlan_AllowStaleKeepsOldBackup(t *testing.T) {
	cfg := Config{MaxBackupAge: 7 * 24 * time.Hour, Concurrency: 2}
	rep, err := BuildPlan(context.Background(), testInventory(), cfg, PlanOptions{AllowStale: true}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range rep.Items {
		if it.ID == "database/old" && it.Status != StatusPlanned {
			t.Fatalf("old = %+v, want planned with allow stale", it)
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := map[string]string{EnvMaxBackupAge: "48h", EnvConcurrency: "5"}
	cfg, err := ConfigFromEnv(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil || cfg.MaxBackupAge != 48*time.Hour || cfg.Concurrency != 5 {
		t.Fatalf("cfg = %+v err = %v", cfg, err)
	}
	env[EnvConcurrency] = "0"
	if _, err := ConfigFromEnv(func(k string) (string, bool) { v, ok := env[k]; return v, ok }); err == nil {
		t.Fatal("zero concurrency must be rejected")
	}
}

func TestServiceRun_PartialReportWithPerResourceStatus(t *testing.T) {
	inv := testInventory()
	inv.dbs = []Database{{Name: "main", Engine: "postgres"}, {Name: "bad", Engine: "postgres"}}
	inv.backups = append(inv.backups, Backup{ID: "b9", Kind: KindDatabase, Database: "bad", Succeeded: true, FinishedAt: testNow.Add(-time.Hour)})
	fr := &fakeRestorer{failFor: "bad", gate: make(chan struct{})}
	svc := &Service{Inventory: inv, Restorer: fr, Config: Config{MaxBackupAge: 7 * 24 * time.Hour, Concurrency: 2}, Now: func() time.Time { return testNow }}

	if _, err := svc.Start(context.Background(), PlanOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Start(context.Background(), PlanOptions{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second start err = %v, want ErrBusy", err)
	}
	close(fr.gate)
	var rep Report
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rep, _, _ = svc.Report(context.Background())
		if rep.State != StateRunning {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rep.State != StatePartial {
		t.Fatalf("state = %q, want partial", rep.State)
	}
	status := map[string]string{}
	for _, it := range rep.Items {
		status[it.ID] = it.Status
	}
	if status["database/main"] != StatusSucceeded || status["database/bad"] != StatusFailed || status["volume/web/uploads"] != StatusSucceeded {
		t.Fatalf("statuses = %v", status)
	}
	if fr.calls.Load() != 3 {
		t.Fatalf("restorer calls = %d, want 3", fr.calls.Load())
	}
}

func TestServiceStart_NotConfigured(t *testing.T) {
	svc := &Service{Inventory: fakeInventory{}, Config: Config{Concurrency: 1}}
	if _, err := svc.Start(context.Background(), PlanOptions{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func waitSettled(t *testing.T, svc *Service) Report {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rep, _, err := svc.Report(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if rep.State != StateRunning {
			return rep
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run did not finish")
	return Report{}
}

func TestServiceStart_OnlyFailedLeavesRestoredDataAlone(t *testing.T) {
	inv := testInventory()
	inv.dbs = []Database{{Name: "main", Engine: "postgres"}, {Name: "bad", Engine: "postgres"}}
	inv.backups = append(inv.backups, Backup{ID: "b9", Kind: KindDatabase, Database: "bad", Succeeded: true, FinishedAt: testNow.Add(-time.Hour)})
	fr := &fakeRestorer{failFor: "bad"}
	svc := &Service{Inventory: inv, Restorer: fr, Config: Config{MaxBackupAge: 7 * 24 * time.Hour, Concurrency: 2}, Now: func() time.Time { return testNow }}

	if _, err := svc.Start(context.Background(), PlanOptions{OnlyFailed: true}); !errors.Is(err, ErrNothingToRetry) {
		t.Fatalf("retry with no run err = %v, want ErrNothingToRetry", err)
	}
	if _, err := svc.Start(context.Background(), PlanOptions{}); err != nil {
		t.Fatal(err)
	}
	waitSettled(t, svc)

	for range 2 {
		before := fr.calls.Load()
		if _, err := svc.Start(context.Background(), PlanOptions{OnlyFailed: true}); err != nil {
			t.Fatal(err)
		}
		rep := waitSettled(t, svc)
		if got := fr.calls.Load() - before; got != 1 {
			t.Fatalf("restorer calls on retry = %d, want 1", got)
		}
		for _, it := range rep.Items {
			if it.ID != "database/bad" && (it.Status != StatusSkipped || it.Reason != ReasonAlreadyRestored) {
				t.Fatalf("item = %+v, want skipped as already restored", it)
			}
		}
	}
}

func TestServiceStart_OnlyFailedReusesTheBackupTheFirstRunChose(t *testing.T) {
	old := Backup{ID: "b1", Kind: KindDatabase, Database: "bad", Succeeded: true, FinishedAt: testNow.Add(-2 * time.Hour)}
	newer := Backup{ID: "b2", Kind: KindDatabase, Database: "bad", Succeeded: true, FinishedAt: testNow.Add(-time.Minute)}
	for name, c := range map[string]struct {
		later []Backup
		want  string
	}{
		"previous backup still there": {later: []Backup{old, newer}, want: "b1"},
		"previous backup gone":        {later: []Backup{newer}, want: "b2"},
	} {
		t.Run(name, func(t *testing.T) {
			inv := fakeInventory{dbs: []Database{{Name: "bad", Engine: "postgres"}}, backups: []Backup{old}}
			svc := &Service{Inventory: inv, Restorer: &fakeRestorer{failFor: "bad"}, Config: Config{Concurrency: 1}, Now: func() time.Time { return testNow }}
			if _, err := svc.Start(context.Background(), PlanOptions{}); err != nil {
				t.Fatal(err)
			}
			waitSettled(t, svc)
			inv.backups = c.later
			svc.Inventory = inv
			if _, err := svc.Start(context.Background(), PlanOptions{OnlyFailed: true}); err != nil {
				t.Fatal(err)
			}
			if rep := waitSettled(t, svc); rep.Items[0].Backup == nil || rep.Items[0].Backup.ID != c.want {
				t.Fatalf("item = %+v, want backup %s", rep.Items[0], c.want)
			}
		})
	}
}

func TestKeepOnlyFailed_BlockedItemOutsideTheRetryNeverBecomesRetryable(t *testing.T) {
	prev := Report{Mode: ModeRun, Items: []Item{{ID: "database/left", Status: StatusSkipped, Reason: ReasonNotRetried}}}
	rep := Report{Items: []Item{
		{ID: "database/left", Status: StatusBlocked, Reason: ReasonNoBackup},
		{ID: "database/new", Status: StatusBlocked, Reason: ReasonNoBackup},
	}}
	keepOnlyFailed(&rep, prev)
	for _, it := range rep.Items {
		if it.Status != StatusSkipped || it.Reason != ReasonNotRetried {
			t.Fatalf("item = %+v, want skipped as not retried", it)
		}
	}
}

func TestServiceStart_SkipsDatabaseBackupsTakenAfterARestore(t *testing.T) {
	restoredAt := testNow.Add(-time.Hour)
	inv := fakeInventory{dbs: []Database{{Name: "db", Engine: "postgres"}}, backups: []Backup{
		{ID: "before", Kind: KindDatabase, Database: "db", Succeeded: true, FinishedAt: restoredAt.Add(-time.Hour)},
		{ID: "empty", Kind: KindDatabase, Database: "db", Succeeded: true, FinishedAt: restoredAt.Add(time.Minute)},
	}}
	svc := &Service{
		Inventory: inv, Restorer: &fakeRestorer{}, Config: Config{Concurrency: 1},
		Now:       func() time.Time { return testNow },
		EmptiedAt: func() (time.Time, error) { return restoredAt, nil },
	}
	for _, want := range []string{"before", "empty"} {
		if _, err := svc.Start(context.Background(), PlanOptions{}); err != nil {
			t.Fatal(err)
		}
		// Once restored, newer backups hold real data again.
		if rep := waitSettled(t, svc); rep.Items[0].Backup == nil || rep.Items[0].Backup.ID != want {
			t.Fatalf("item = %+v, want backup %s", rep.Items[0], want)
		}
	}
}

func TestMarkInterrupted(t *testing.T) {
	rep := Report{Mode: ModeRun, State: StateRunning, Items: []Item{{ID: "a", Status: StatusSucceeded}, {ID: "b", Status: StatusRunning}}}
	markInterrupted(&rep)
	if rep.Items[1].Status != StatusFailed || rep.State != StatePartial || !hasRetryable(rep) {
		t.Fatalf("rep = %+v", rep)
	}
}
