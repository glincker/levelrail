package cpbackup

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store/storetest"
)

func scheduledManager(t *testing.T, n int) *Manager {
	t.Helper()
	m := NewManager(storetest.Open(t), t.TempDir())
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	i := 0
	m.now = func() time.Time { i++; return base.Add(time.Duration(i) * time.Hour) }
	for j := 0; j < n; j++ {
		if _, err := m.CreateScheduled(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestPruneKeepsNewestN(t *testing.T) {
	m := scheduledManager(t, 6)
	if n, err := m.Prune(5); err != nil || n != 1 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	list, _ := m.List()
	if len(list) != 5 || list[len(list)-1].Name == "" {
		t.Fatalf("list = %d", len(list))
	}
}

func TestPruneZeroStillKeepsOne(t *testing.T) {
	m := scheduledManager(t, 3)
	if _, err := m.Prune(0); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(); len(list) != 1 {
		t.Fatalf("kept %d, want 1", len(list))
	}
}

func TestPruneNeverDeletesLastGoodBackup(t *testing.T) {
	m := scheduledManager(t, 3)
	names, _ := sortedScheduled(m)
	// Corrupt the newest, so the middle one is the only good copy kept or spared.
	if err := os.WriteFile(filepath.Join(m.dir, names[2]), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.dir, names[1]), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prune(1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, names[0])); err != nil {
		t.Fatal("the only verified backup was deleted")
	}
}

func TestPruneDeletesNothingWhenNothingVerifies(t *testing.T) {
	m := scheduledManager(t, 3)
	names, _ := sortedScheduled(m)
	for _, n := range names {
		_ = os.WriteFile(filepath.Join(m.dir, n), []byte("bad"), 0o600)
	}
	if n, _ := m.Prune(1); n != 0 {
		t.Fatalf("removed %d with no verified backup", n)
	}
}

func TestPruneIgnoresSymlinksAndOutsideFiles(t *testing.T) {
	m := scheduledManager(t, 3)
	outside := filepath.Join(t.TempDir(), "levelrail-20200101T000000Z.db")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(m.dir, "levelrail-20200101T000000Z.db")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks unsupported")
	}
	if err := os.WriteFile(link+scheduledSuffix, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prune(1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("file behind a symlink was deleted")
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatal("symlink entry was touched")
	}
}

func TestPruneRefusesSymlinkedBackupDir(t *testing.T) {
	src := scheduledManager(t, 3)
	root := t.TempDir()
	link := filepath.Join(root, DirName)
	if err := os.Symlink(src.dir, link); err != nil {
		t.Skip("symlinks unsupported")
	}
	m := &Manager{db: src.db, dir: link, now: src.now}
	if n, _ := m.Prune(1); n != 0 {
		t.Fatalf("pruned %d through a symlinked dir", n)
	}
}

func TestPruneSkipsManualBackups(t *testing.T) {
	m := scheduledManager(t, 0)
	for i := 0; i < 3; i++ {
		if _, err := m.Create(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := m.Prune(1); n != 0 {
		t.Fatalf("pruned %d manual backups", n)
	}
}

func TestTickSkipsOnLowDisk(t *testing.T) {
	m := scheduledManager(t, 0)
	orig := diskFree
	t.Cleanup(func() { diskFree = orig })
	diskFree = func(string) (int64, error) { return 10 << 20, nil }
	m.tick(context.Background(), Tuning{Interval: time.Hour, Retain: 5, MinFreeBytes: 512 << 20}, slog.Default())
	if list, _ := m.List(); len(list) != 0 {
		t.Fatal("backup taken despite low disk")
	}
	if LocalBackupStatus().LastSkip == "" {
		t.Fatal("skip not recorded")
	}
}

func TestTickRespectsInterval(t *testing.T) {
	m := scheduledManager(t, 0)
	tn := Tuning{Interval: 24 * time.Hour, Retain: 5}
	m.tick(context.Background(), tn, slog.Default())
	m.tick(context.Background(), tn, slog.Default())
	if list, _ := m.List(); len(list) != 1 {
		t.Fatalf("got %d backups, want 1", len(list))
	}
}

func TestRotationReportsKeptPruneAndNextRun(t *testing.T) {
	m := scheduledManager(t, 7)
	orig := diskFree
	t.Cleanup(func() { diskFree = orig })
	diskFree = func(string) (int64, error) { return 3 << 30, nil }
	r := m.Rotation(5, 24*time.Hour)
	if r.ScheduledCount != 7 || r.PrunePending != 2 {
		t.Fatalf("rotation = %+v, want 7 kept and 2 pending", r)
	}
	if !r.FreeKnown || r.FreeBytes != 3<<30 {
		t.Fatalf("free = %d known=%v", r.FreeBytes, r.FreeKnown)
	}
	newest, _, _ := m.Newest()
	if !r.NextRunAt.Equal(newest.Add(24 * time.Hour)) {
		t.Fatalf("next run = %v, want newest plus interval", r.NextRunAt)
	}
	if off := m.Rotation(5, 0); !off.NextRunAt.IsZero() {
		t.Fatal("next run set while the schedule is off")
	}
}
