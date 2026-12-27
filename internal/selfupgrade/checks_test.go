package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Adding an entry here means a new way to strand an install. It needs the upgrade design changed first.
func TestBlockerListIsClosed(t *testing.T) {
	want := []string{"breaking_ack", "database_compatible", "release_authentic", "safety_copy", "server_control", "target_runs"}
	got := make([]string, 0, len(blockers))
	for id := range blockers {
		got = append(got, id)
	}
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blockers = %v, want %v", got, want)
	}
	for _, id := range append([]string{CheckRestore, CheckAgents, "a_check_from_the_future"}, got...) {
		if mayBlock(id, VerdictInconclusive) || mayBlock(id, VerdictProven) || mayBlock(id, VerdictBad) != blockers[id] {
			t.Errorf("%s: only a bad verdict of a listed check may block", id)
		}
	}
	for _, step := range []string{StepGuard, StepDownload, StepChecksum, StepSignature, StepProbe, StepBackup, StepMigrationCheck, StepStop} {
		if !blockers[blockerFor(step, errors.New("x"))] {
			t.Errorf("a failure at %s has no blocker id", step)
		}
	}
}

func warnedChecks(a Attempt) []string {
	var ids []string
	for _, s := range a.Steps {
		for _, w := range s.Warnings {
			ids = append(ids, w.Check)
		}
	}
	return ids
}

func TestApplyContinuesPastAFailedCheckOnlyWithASafetyCopy(t *testing.T) {
	boom := errors.New("boom")
	sound := func(context.Context, string) error { return nil }
	for name, tt := range map[string]struct {
		setup   func(h *fakeHost, d *Deps)
		outcome string
		binary  string
		db      string
		warned  []string
	}{
		"failed restore check": {func(_ *fakeHost, d *Deps) {
			d.VerifyBackup = func(context.Context, string) (string, error) { return "", boom }
		}, OutcomeSucceeded, "NEW", "db-v11-by-new", []string{CheckRestore}},
		"restore check failed and copy damaged": {func(_ *fakeHost, d *Deps) {
			d.VerifyBackup = func(context.Context, string) (string, error) { return "", boom }
			d.ConfirmBackup = func(context.Context, string) error { return boom }
		}, OutcomeFailed, "OLD", "db-v10", nil},
		"copy damaged with the restore check skipped": {func(_ *fakeHost, d *Deps) {
			d.SkipRestoreCheck = true
			d.ConfirmBackup = func(context.Context, string) error { return boom }
		}, OutcomeFailed, "OLD", "db-v10", nil},
		"restore check failed and copy unconfirmed": {func(_ *fakeHost, d *Deps) {
			d.VerifyBackup = func(context.Context, string) (string, error) { return "", boom }
			d.ConfirmBackup = nil
		}, OutcomeFailed, "OLD", "db-v10", nil},
		"backup fails": {func(h *fakeHost, _ *Deps) { h.backupErr = boom }, OutcomeFailed, "OLD", "db-v10", nil},
		"restore point with the keys not stored": {func(_ *fakeHost, d *Deps) {
			d.RestorePoint = func(context.Context, Attempt, string) (string, error) { return "", boom }
		}, OutcomeFailed, "OLD", "db-v10", nil},
		"migration test did not finish": {func(h *fakeHost, _ *Deps) {
			h.migrateErr = fmt.Errorf("%w: killed", ErrCheckInconclusive)
		}, OutcomeSucceeded, "NEW", "db-v11-by-new", []string{CheckDatabase}},
		"no master key to copy": {func(_ *fakeHost, d *Deps) {
			d.RestorePoint = func(context.Context, Attempt, string) (string, error) { return "rp-1", ErrNoMasterKeyCopy }
		}, OutcomeSucceeded, "NEW", "db-v11-by-new", []string{CheckKeyCopy}},
		"migration fails": {func(h *fakeHost, _ *Deps) { h.migrateErr = boom }, OutcomeFailed, "OLD", "db-v10", nil},
		"agents missing": {func(_ *fakeHost, d *Deps) {
			d.Verify = func(context.Context, time.Duration, VerifyExpect) (string, error) {
				return "readyz ok", ErrAgentsMissing
			}
		}, OutcomeSucceeded, "NEW", "db-v11-by-new", []string{CheckAgents}},
		"failed restore check, then unhealthy": {func(_ *fakeHost, d *Deps) {
			d.VerifyBackup = func(context.Context, string) (string, error) { return "", boom }
			d.Verify = func(context.Context, time.Duration, VerifyExpect) (string, error) { return "", boom }
		}, OutcomeRolledBack, "OLD", "db-v10", []string{CheckRestore}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newFakeHost(t)
			h.startMigrates = 11
			d := h.deps()
			d.ConfirmBackup = sound
			var audited []string
			d.Audit = func(_ context.Context, s string) error { audited = append(audited, s); return nil }
			tt.setup(h, &d)
			a, err := Apply(context.Background(), d, req())
			if a.Outcome != tt.outcome || (err == nil) != (tt.outcome == OutcomeSucceeded) {
				t.Fatalf("outcome = %s err = %v, want %s", a.Outcome, err, tt.outcome)
			}
			if h.read(h.bin) != tt.binary || h.read(h.liveDB) != tt.db || !h.running {
				t.Fatalf("binary = %s db = %s running = %v", h.read(h.bin), h.read(h.liveDB), h.running)
			}
			if got := warnedChecks(a); !reflect.DeepEqual(got, tt.warned) {
				t.Fatalf("warnings = %v, want %v", got, tt.warned)
			}
			if a.Outcome == OutcomeSucceeded && !strings.Contains(audited[len(audited)-1], tt.warned[0]) {
				t.Fatalf("audit entry %q does not name the warning", audited[len(audited)-1])
			}
			if a.Outcome == OutcomeFailed && !blockers[a.Steps[len(a.Steps)-1].Check] {
				t.Fatalf("blocked by %q, which is not on the list", a.Steps[len(a.Steps)-1].Check)
			}
		})
	}
}

func TestDamagedFirstBackupIsReplacedByASoundSecond(t *testing.T) {
	h := newFakeHost(t)
	d := h.deps()
	n := 0
	d.Backup = func(context.Context) (BackupInfo, error) {
		n++
		p := filepath.Join(h.dir, fmt.Sprintf("snap-%d.db", n))
		h.write(p, h.read(h.liveDB))
		return BackupInfo{Name: filepath.Base(p), SnapshotPath: p}, nil
	}
	d.ConfirmBackup = func(_ context.Context, p string) error {
		if strings.HasSuffix(p, "snap-1.db") {
			return errors.New("damaged")
		}
		return nil
	}
	a, err := Apply(context.Background(), d, req())
	if err != nil || a.BackupName != "snap-2.db" || !strings.HasSuffix(a.SnapshotPath, "snap-2.db") || len(warnedChecks(a)) != 0 {
		t.Fatalf("backup = %q path = %q err = %v", a.BackupName, a.SnapshotPath, err)
	}
}

func TestContainerPrepareWarnsOnRestoreCheckAndBlocksOnBackup(t *testing.T) {
	boom := errors.New("boom")
	for name, tt := range map[string]struct {
		backup, confirm error
		handed          bool
	}{
		"restore check fails": {nil, nil, true},
		"backup fails":        {boom, nil, false},
		"copy damaged":        {nil, boom, false},
	} {
		t.Run(name, func(t *testing.T) {
			handed := false
			d := ContainerPrepareDeps{Deps: Deps{Journal: NewJournal(t.TempDir())}}
			d.DBSchema = func(context.Context) (int, error) { return 1, nil }
			d.Backup = func(context.Context) (BackupInfo, error) { return BackupInfo{Name: "b", SnapshotPath: "/b"}, tt.backup }
			d.ConfirmBackup = func(context.Context, string) error { return tt.confirm }
			d.VerifyBackup = func(context.Context, string) (string, error) { return "", boom }
			d.ResolveImage = func(context.Context, string) (string, string, error) { return "sha256:x", "", nil }
			d.Pull = func(context.Context, string, func(Progress)) error { return nil }
			d.ProbeImage = func(context.Context) (ProbeInfo, error) { return ProbeInfo{Version: "v1.1.0", Schema: 2}, nil }
			d.MigrateImage = func(context.Context, string) (int, error) { return 2, nil }
			d.Handoff = func(context.Context, Attempt) error { handed = true; return nil }
			a, _ := PrepareContainer(context.Background(), d, Request{ID: "su-1", CurrentVersion: "v1.0.0", TargetVersion: "v1.1.0"})
			if handed != tt.handed || (len(warnedChecks(a)) == 1) != tt.handed {
				t.Fatalf("handed = %v warnings = %v error = %q", handed, warnedChecks(a), a.Error)
			}
		})
	}
}

func TestSwitchContainerKeepsAHealthyReleaseWithMissingAgents(t *testing.T) {
	f := &switchFake{schema: 1, fail: map[string]error{"verify": ErrAgentsMissing}}
	// An attempt prepared by an older release carries no safety copy mark; the archive provides it.
	a := Attempt{ID: "su-1", Outcome: OutcomeRunning, FromSchema: 1, ToSchema: 2}
	got, err := SwitchContainer(context.Background(), f.deps(NewJournal(t.TempDir())), a, SwitchOptions{HealthTimeout: time.Second})
	if err != nil || got.Outcome != OutcomeSucceeded || !reflect.DeepEqual(warnedChecks(got), []string{CheckAgents}) {
		t.Fatalf("outcome = %s warnings = %v err = %v", got.Outcome, warnedChecks(got), err)
	}
}

func TestSignatureCheckRetriesOnlyTemporaryFailures(t *testing.T) {
	for name, tt := range map[string]struct {
		err       error
		healOn    int
		calls     int
		outcome   string
		temporary bool
	}{
		"trust data back on the second try": {Temporary(ErrSignaturePinned), 2, 2, OutcomeSucceeded, false},
		"trust data never back":             {Temporary(ErrSignaturePinned), 9, 3, OutcomeRefused, true},
		"invalid signature":                 {ErrSignatureInvalid, 9, 1, OutcomeRefused, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newFakeHost(t)
			d := h.deps()
			d.Limits = DefaultLimits()
			d.Limits.CheckRetry = time.Millisecond
			calls := 0
			d.VerifySig = func(context.Context, string, string) (string, error) {
				if calls++; calls >= tt.healOn {
					return "ok", nil
				}
				return "", tt.err
			}
			a, err := Apply(context.Background(), d, req())
			if calls != tt.calls || a.Outcome != tt.outcome {
				t.Fatalf("calls = %d outcome = %s err = %v", calls, a.Outcome, err)
			}
			if tt.outcome == OutcomeRefused {
				if last := a.Steps[len(a.Steps)-1]; last.Temporary != tt.temporary || last.Check != CheckAuthentic || h.stops != 0 {
					t.Fatalf("last step = %+v stops = %d", last, h.stops)
				}
			}
		})
	}
}

func TestKeepKeysCopiesPrivatelyThroughALink(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "master.key")
	if err := os.WriteFile(key, []byte("not-a-real-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(key, link); err != nil {
		t.Fatal(err)
	}
	rp := NewRestorePoints(dir)
	if err := rp.KeepKeys("rp-1", map[string]string{"master.key": link}); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(rp.dir("rp-1"), rpKeys)
	entries, err := os.ReadDir(kept)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v err = %v", entries, err)
	}
	info, err := os.Lstat(filepath.Join(kept, "master.key"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key copy mode = %v err = %v, want 0600", info, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(kept, "master.key")); string(raw) != "not-a-real-key" { //nolint:gosec // test temp dir
		t.Fatal("key copy differs")
	}
	if err := rp.KeepKeys("rp-2", map[string]string{"master.key": dir}); err == nil {
		t.Fatal("a key that cannot be copied must be an error")
	}
}

func TestSlowMigrationTestGetsMoreTimeAndAWiderHealthWindow(t *testing.T) {
	const limit = 40 * time.Millisecond
	for name, tt := range map[string]struct {
		needs   time.Duration
		outcome string
	}{
		"done on the longer try": {limit + limit/2, OutcomeSucceeded},
		"never done":             {time.Hour, OutcomeFailed},
	} {
		t.Run(name, func(t *testing.T) {
			h := newFakeHost(t)
			d := h.deps()
			d.ConfirmBackup = func(context.Context, string) error { return nil }
			d.Limits = DefaultLimits()
			d.Limits.MigrateCheck = limit
			tries := 0
			d.MigrateTest = func(ctx context.Context, _, _ string) (int, error) {
				tries++
				select {
				case <-ctx.Done():
					return -1, fmt.Errorf("%w: killed", ErrCheckInconclusive)
				case <-time.After(tt.needs):
					return 11, nil
				}
			}
			var window time.Duration
			d.Verify = func(_ context.Context, w time.Duration, _ VerifyExpect) (string, error) { window = w; return "ok", nil }
			r := req()
			r.HealthTimeout = time.Minute
			a, err := Apply(context.Background(), d, r)
			if a.Outcome != tt.outcome || tries != 2 {
				t.Fatalf("outcome = %s tries = %d err = %v", a.Outcome, tries, err)
			}
			if tt.outcome == OutcomeSucceeded {
				if window < time.Minute+tt.needs {
					t.Fatalf("health window = %s, want room for the migration", window)
				}
				return
			}
			if last := a.Steps[len(a.Steps)-1]; !last.Temporary || last.Check != CheckDatabase || h.stops != 0 || len(warnedChecks(a)) != 0 {
				t.Fatalf("last step = %+v stops = %d, want a refusal that can be retried", last, h.stops)
			}
		})
	}
}

func TestRestoreArchiveFallsBackToTheUneditedDatabase(t *testing.T) {
	dir, ctx := t.TempDir(), context.Background()
	path := filepath.Join(dir, archiveDBFile)
	seedUneditableDB(t, path)
	info, err := CreateArchive(ctx, dir, "su-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareRestoredDB(ctx, path, time.Now()); err == nil {
		t.Fatal("the seed does not make the edits fail")
	}
	if _, err := RestoreArchive(ctx, dir, info.Path, time.Now()); err != nil {
		t.Fatalf("no database came back: %v", err)
	}
	if err := ConfirmBackup(ctx, path); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, stagingPrefix+"*")); len(left) != 0 {
		t.Fatalf("staging left behind: %v", left)
	}
}

// seedUneditableDB makes a sound database in which the edits of a restore always fail.
func seedUneditableDB(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{
		`INSERT INTO pending_teardowns (name, created_at) VALUES ('a', '2020-01-01T00:00:00Z')`,
		`CREATE TRIGGER no_edits BEFORE DELETE ON pending_teardowns BEGIN SELECT RAISE(ABORT, 'no edits'); END`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
}
