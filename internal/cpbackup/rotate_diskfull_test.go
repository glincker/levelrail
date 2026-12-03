package cpbackup

import (
	"context"
	"log/slog"
	"os"
	"syscall"
	"testing"
	"time"
)

// fullDiskSnapshotter writes a partial temp file like a real copy would, then fails with ENOSPC.
type fullDiskSnapshotter struct {
	Snapshotter
	full bool
}

func (f *fullDiskSnapshotter) SnapshotTo(ctx context.Context, dest string) (int64, string, error) {
	if !f.full {
		return f.Snapshotter.SnapshotTo(ctx, dest)
	}
	// The real writer cleans its temp file on failure; nothing is left at dest.
	return 0, "", &os.PathError{Op: "write", Path: dest, Err: syscall.ENOSPC}
}

// A backup that dies on a full disk must not prune the previous good ones, must leave
// nothing that looks like a valid archive, must show in status, and the next run recovers.
func TestChaosPack_BackupDiskFull_NoPruneNoPartialStatusAndRecovers(t *testing.T) {
	if testing.Short() {
		t.Skip("opens real databases")
	}
	m := scheduledManager(t, 3)
	fs := &fullDiskSnapshotter{Snapshotter: m.db, full: true}
	m.db = fs
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return base }

	origFree := diskFree
	t.Cleanup(func() { diskFree = origFree })
	diskFree = func(string) (int64, error) { return 1 << 40, nil }

	tn := Tuning{Interval: time.Hour, Retain: 1}
	m.tick(context.Background(), tn, slog.Default())

	list, err := m.List()
	if err != nil || len(list) != 3 {
		t.Fatalf("after failed run List = %d entries, %v; want the 3 previous backups, no partial", len(list), err)
	}
	for _, in := range list {
		if !m.verified(in.Name) {
			t.Fatalf("previous backup %s no longer verifies", in.Name)
		}
	}
	st := LocalBackupStatus()
	if st.LastError == "" || st.LastErrorAt.IsZero() {
		t.Fatalf("failure not shown in status: %+v", st)
	}

	fs.full = false
	m.tick(context.Background(), tn, slog.Default())
	list, _ = m.List()
	if len(list) != 1 || !m.verified(list[0].Name) {
		t.Fatalf("after recovery want exactly the new verified backup (retain 1), got %d", len(list))
	}
	if st := LocalBackupStatus(); st.LastError != "" || st.LastOKAt.IsZero() {
		t.Fatalf("status not cleared after success: %+v", st)
	}
}
