package cpbackup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func TestManager_CreateListPrune(t *testing.T) {
	ctx := context.Background()
	m := NewManager(storetest.Open(t), t.TempDir())
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tick := 0
	m.now = func() time.Time { tick++; return base.Add(time.Duration(tick) * time.Minute) }

	manual, err := m.Create(ctx)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, err := m.CreateScheduled(ctx); err != nil {
			t.Fatalf("scheduled: %v", err)
		}
	}
	n, err := m.Prune(2)
	if err != nil || n != 2 {
		t.Fatalf("prune = %d, %v; want 2", n, err)
	}
	list, err := m.List()
	if err != nil || len(list) != 3 {
		t.Fatalf("list = %d, %v; want 3 (1 manual + 2 scheduled)", len(list), err)
	}
	if list[0].Name < list[1].Name {
		t.Errorf("list not newest first: %v", list)
	}
	found := false
	for _, i := range list {
		found = found || i.Name == manual.Name
	}
	if !found {
		t.Error("manual backup was pruned")
	}
}

func TestManager_SameSecondDoesNotCollide(t *testing.T) {
	ctx := context.Background()
	m := NewManager(storetest.Open(t), t.TempDir())
	m.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	a, err := m.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name == b.Name {
		t.Fatal("names collided")
	}
}

func TestBackupDue_ZeroNextIsNeverDue(t *testing.T) {
	s := &Service{}
	last := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	cfg := store.CPDRSettings{LastBackupAt: last, LastDrillAt: last, LastBackupKey: "k"}
	now := last.Add(400 * 24 * time.Hour)
	if due, _ := s.backupDue(cfg, Effective{Schedule: "0 0 30 2 *"}, now); due {
		t.Fatal("impossible backup schedule reported due")
	}
	if s.drillDue(cfg, Effective{DrillSchedule: "0 0 30 2 *"}, now) {
		t.Fatal("impossible drill schedule reported due")
	}
	leap := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	cfg.LastBackupAt = leap
	if due, _ := s.backupDue(cfg, Effective{Schedule: "0 0 29 2 *"}, leap.Add(time.Hour)); due {
		t.Fatal("leap schedule due right after it fired")
	}
	if due, _ := s.backupDue(cfg, Effective{Schedule: "0 0 29 2 *"}, time.Date(2032, 2, 29, 0, 0, 0, 0, time.UTC)); !due {
		t.Fatal("next leap day not due")
	}
}

// Listing runs on dashboard requests, so it must not re-read every snapshot.
func TestManager_ListUsesRecordedChecksum(t *testing.T) {
	m := NewManager(storetest.Open(t), t.TempDir())
	made, err := m.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.dir, made.Name)
	if err := os.WriteFile(path, make([]byte, made.SizeBytes), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := m.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
	if list[0].SHA256 != made.SHA256 || list[0].SizeBytes != made.SizeBytes {
		t.Errorf("list = %s/%d, want the recorded %s/%d", list[0].SHA256, list[0].SizeBytes, made.SHA256, made.SizeBytes)
	}
	f, opened, err := m.Open(made.Name)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if opened.SHA256 == made.SHA256 {
		t.Error("open must hash the bytes it is about to serve")
	}
}

func TestManager_ListHashesSnapshotWithoutUsableRecord(t *testing.T) {
	m := NewManager(storetest.Open(t), t.TempDir())
	made, err := m.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(m.dir, made.Name+checksumSuffix)
	for _, content := range []string{"", "not a checksum"} {
		if err := os.WriteFile(record, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		list, err := m.List()
		if err != nil || len(list) != 1 || list[0].SHA256 != made.SHA256 {
			t.Fatalf("record %q: list = %v, %v", content, list, err)
		}
	}
}
