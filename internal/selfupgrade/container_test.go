package selfupgrade

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchiveRestoresExactlyWhatWasThere(t *testing.T) {
	dir, ctx := t.TempDir(), context.Background()
	writeTree(t, dir, map[string]string{"levelrail.db": "old", "certs/a.pem": "cert", "control-plane-backups/b.db": "kept"})
	info, err := CreateArchive(ctx, dir, "su-1")
	if err != nil || info.Files != 2 {
		t.Fatalf("archive = %+v, %v", info, err)
	}
	// What a failed release leaves: a migrated database, a WAL and new files.
	writeTree(t, dir, map[string]string{"levelrail.db": "migrated", "levelrail.db-wal": "wal", "certs/b.pem": "new", "control-plane-backups/c.db": "later"})
	aside, err := RestoreArchive(ctx, dir, info.Path, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "levelrail.db")); string(raw) != "old" { //nolint:gosec // test temp dir
		t.Errorf("database = %q", raw)
	}
	for _, gone := range []string{"levelrail.db-wal", "certs/b.pem"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("%s survived the restore", gone)
		}
		if _, err := os.Stat(filepath.Join(aside, gone)); err != nil {
			t.Errorf("%s was not kept aside: %v", gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "control-plane-backups/c.db")); err != nil {
		t.Errorf("stored backups must stay: %v", err)
	}
}

func TestRestoreRefusesADamagedArchive(t *testing.T) {
	dir, ctx := t.TempDir(), context.Background()
	writeTree(t, dir, map[string]string{"levelrail.db": "live"})
	info, err := CreateArchive(ctx, dir, "su-1")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(info.Path)
	raw[len(raw)/2] ^= 0xff
	if err := os.WriteFile(info.Path, raw, 0o600); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	if _, err := RestoreArchive(ctx, dir, info.Path, time.Now()); !errors.Is(err, ErrArchive) {
		t.Fatalf("err = %v, want ErrArchive", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "levelrail.db")); string(raw) != "live" { //nolint:gosec // test temp dir
		t.Errorf("live data was touched: %q", raw)
	}
}

type switchFake struct {
	calls  []string
	schema int
	fail   map[string]error
}

func (f *switchFake) do(name string) error { f.calls = append(f.calls, name); return f.fail[name] }

func (f *switchFake) deps(j *Journal) ContainerSwitchDeps {
	d := ContainerSwitchDeps{Deps: Deps{Journal: j}}
	d.DBSchema = func(context.Context) (int, error) { return f.schema, nil }
	d.Stop = func(context.Context) error { return f.do("stop") }
	d.Start = func(context.Context) error { return f.do("start-old") }
	d.WaitHealthy = func(context.Context, time.Duration) error { return f.do("old-healthy") }
	d.RestoreDB = func(context.Context, string) (string, error) { return "aside", f.do("restore") }
	d.Archive = func(context.Context) (ArchiveInfo, error) { return ArchiveInfo{Path: "/x/a.tar.gz"}, f.do("archive") }
	d.Create = func(context.Context) (string, error) { return "", f.do("create") }
	d.StartNew = func(context.Context) error { f.schema = 2; return f.do("start-new") }
	d.Verify = func(context.Context, time.Duration, VerifyExpect) (string, error) { return "", f.do("verify") }
	d.Settle = func(context.Context) { _ = f.do("settle") }
	return d
}

func TestSwitchContainer(t *testing.T) {
	boom := errors.New("boom")
	past := []StepRecord{{Name: StepStop, Status: StatusOK}, {Name: StepSwap, Status: StatusOK}}
	for name, tt := range map[string]struct {
		fail    map[string]error
		steps   []StepRecord
		current string
		schema  int
		want    string
		outcome string
	}{
		"success":                     {schema: 1, want: "stop archive create start-new verify settle", outcome: OutcomeSucceeded},
		"archive fails, old restarts": {schema: 1, fail: map[string]error{"archive": boom}, want: "stop archive start-old", outcome: OutcomeFailed},
		"create fails, no data lost":  {schema: 1, fail: map[string]error{"create": boom}, want: "stop archive create stop start-old old-healthy", outcome: OutcomeRolledBack},
		"unhealthy after migrating":   {schema: 1, fail: map[string]error{"verify": boom}, want: "stop archive create start-new verify stop restore start-old old-healthy", outcome: OutcomeRolledBack},
		"unhealthy, same schema":      {schema: 2, fail: map[string]error{"verify": boom}, want: "stop archive create start-new verify stop restore start-old old-healthy", outcome: OutcomeRolledBack},
		"rebooted after the swap":     {schema: 2, steps: past, want: "stop restore start-old old-healthy", outcome: OutcomeRolledBack},
		"rebooted while stopping":     {schema: 1, current: StepStop, want: "stop start-old old-healthy", outcome: OutcomeRolledBack},
		"rebooted once healthy":       {schema: 2, steps: append(past[:2:2], StepRecord{Name: StepHealth, Status: StatusOK}), want: "settle", outcome: OutcomeSucceeded},
	} {
		t.Run(name, func(t *testing.T) {
			f := &switchFake{schema: tt.schema, fail: tt.fail}
			a := Attempt{ID: "su-1", Outcome: OutcomeRunning, FromSchema: tt.schema, ToSchema: 2, Steps: tt.steps, Current: tt.current}
			if len(tt.steps) > 0 {
				a.SnapshotPath = "/x/a.tar.gz"
			}
			j := NewJournal(t.TempDir())
			got, _ := SwitchContainer(context.Background(), f.deps(j), a, SwitchOptions{HealthTimeout: time.Second})
			if calls := strings.Join(f.calls, " "); calls != tt.want || got.Outcome != tt.outcome {
				t.Fatalf("calls = %q outcome = %q (%s), want %q %q", calls, got.Outcome, got.Error, tt.want, tt.outcome)
			}
			if left, _ := j.Running(); len(left) != 0 {
				t.Error("the attempt still blocks later upgrades")
			}
		})
	}
}

func TestPrepareContainerNeverHandsOverAnUnverifiedImage(t *testing.T) {
	boom := errors.New("boom")
	for name, tt := range map[string]struct {
		sig     error
		version string
		handed  bool
		outcome string
	}{
		"verified":      {nil, "v1.1.0", true, OutcomeRunning},
		"bad signature": {boom, "v1.1.0", false, OutcomeRefused},
		"wrong version": {nil, "v1.2.0", false, OutcomeRefused},
	} {
		t.Run(name, func(t *testing.T) {
			handed, pulled := false, false
			d := ContainerPrepareDeps{Deps: Deps{Journal: NewJournal(t.TempDir())}}
			d.DBSchema = func(context.Context) (int, error) { return 1, nil }
			d.Backup = func(context.Context) (BackupInfo, error) { return BackupInfo{Name: "b", SnapshotPath: "/b"}, nil }
			d.ResolveImage = func(context.Context, string) (string, string, error) { return "sha256:x", "", tt.sig }
			d.Pull = func(context.Context, string, func(Progress)) error { pulled = true; return nil }
			d.ProbeImage = func(context.Context) (ProbeInfo, error) { return ProbeInfo{Version: tt.version, Schema: 2}, nil }
			d.MigrateImage = func(context.Context, string) (int, error) { return 2, nil }
			d.Handoff = func(context.Context, Attempt) error { handed = true; return nil }
			got, _ := PrepareContainer(context.Background(), d, Request{ID: "su-1", CurrentVersion: "v1.0.0", TargetVersion: "v1.1.0"})
			if handed != tt.handed || got.Outcome != tt.outcome || (tt.sig != nil && pulled) {
				t.Fatalf("handed = %v pulled = %v outcome = %q (%s)", handed, pulled, got.Outcome, got.Error)
			}
		})
	}
}

// A rollback that cannot bring the old container back must stay open for the
// restarted helper, and still start something when the attempts run out.
func TestSwitchContainerRetriesARollbackUntilTheOldServerRuns(t *testing.T) {
	boom := errors.New("boom")
	for name, tt := range map[string]struct {
		broken   string
		healOn   int
		outcomes []string
		last     string
	}{
		"restore heals": {"restore", 2, []string{OutcomeRunning, OutcomeRolledBack}, "stop restore start-old old-healthy"},
		"start heals":   {"start-old", 2, []string{OutcomeRunning, OutcomeRolledBack}, "stop restore start-old old-healthy"},
		"restore never": {"restore", 9, []string{OutcomeRunning, OutcomeRunning, OutcomeFailed}, "stop restore start-old"},
		"stop never":    {"stop", 9, []string{OutcomeRunning, OutcomeRunning, OutcomeFailed}, "stop start-old"},
	} {
		t.Run(name, func(t *testing.T) {
			j := NewJournal(t.TempDir())
			// The soak failed after a good health step: a resume must not call that a success.
			a := Attempt{ID: "su-1", Outcome: OutcomeRunning, FromSchema: 1, ToSchema: 2, SnapshotPath: "/x/a.tar.gz", Steps: []StepRecord{
				{Name: StepStop, Status: StatusOK}, {Name: StepSwap, Status: StatusOK}, {Name: StepHealth, Status: StatusOK}, {Name: StepSoak, Status: StatusFailed, Detail: "sick"},
			}}
			var f *switchFake
			for i, want := range tt.outcomes {
				f = &switchFake{schema: 2, fail: map[string]error{}}
				if i+1 < tt.healOn {
					f.fail[tt.broken] = boom
				}
				d := f.deps(j)
				d.Limits = DefaultLimits()
				d.Limits.RollbackAttempts = 3
				got, err := SwitchContainer(context.Background(), d, a, SwitchOptions{HealthTimeout: time.Second})
				if got.Outcome != want || errors.Is(err, ErrRollbackRetry) != (want == OutcomeRunning) {
					t.Fatalf("run %d: outcome = %q err = %v, want %q", i+1, got.Outcome, err, want)
				}
				if saved, _ := j.List(); len(saved) != 1 || saved[0].Outcome != want {
					t.Fatalf("run %d: journal = %+v", i+1, saved)
				}
				a = got
			}
			if calls := strings.Join(f.calls, " "); calls != tt.last {
				t.Errorf("last run = %q, want %q", calls, tt.last)
			}
		})
	}
}

func TestRequireIdleRefusesOpenAndUnreadableJournals(t *testing.T) {
	j := NewJournal(t.TempDir())
	if err := j.RequireIdle(); err != nil {
		t.Fatalf("empty journal: %v", err)
	}
	if err := j.Save(Attempt{ID: "su-1", Outcome: OutcomeRunning}); err != nil {
		t.Fatal(err)
	}
	if err := j.RequireIdle(); !errors.Is(err, ErrBusy) {
		t.Errorf("running attempt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(j.Dir, "su-1.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := j.RequireIdle(); !errors.Is(err, ErrBusy) {
		t.Errorf("damaged journal: %v", err)
	}
}

func TestRestoreArchiveDropsOldRemovals(t *testing.T) {
	dir, ctx := t.TempDir(), context.Background()
	path := filepath.Join(dir, archiveDBFile)
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDatabaseTeardownJob(ctx, "orders", "", true); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := CreateArchive(ctx, dir, "su-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreArchive(ctx, dir, info.Path, time.Now()); err != nil {
		t.Fatal(err)
	}
	if db, err = store.Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if jobs, err := db.ListDatabaseTeardownJobs(ctx); err != nil || len(jobs) != 0 {
		t.Fatalf("jobs = %+v, %v, want the old purge gone", jobs, err)
	}
}
