package selfupgrade

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRollbackKeepsWritesBetweenBackupAndStop(t *testing.T) {
	h := newFakeHost(t)
	h.startMigrates = 11
	h.healthy = func() error { return errors.New("boom") }
	d := h.deps()
	// A revocation lands while the dry run runs, after the first snapshot.
	d.MigrateTest = func(context.Context, string, string) (int, error) {
		h.write(h.liveDB, "db-v10-revoked")
		return 11, nil
	}
	a, err := Apply(context.Background(), d, req())
	if a.Outcome != OutcomeRolledBack || !a.DatabaseRestored {
		t.Fatalf("outcome %s restored %v err %v", a.Outcome, a.DatabaseRestored, err)
	}
	if got := h.read(h.liveDB); got != "db-v10-revoked" {
		t.Fatalf("db = %s, want the write made before the stop kept", got)
	}
}

func TestSchemaChangedDetectsLowNumberedMigration(t *testing.T) {
	h := newFakeHost(t)
	h.healthy = func() error { return errors.New("boom") }
	set := "10:aaaa"
	d := h.deps()
	d.DBMigrationSet = func(context.Context) (string, error) { return set, nil }
	start := d.Start
	// The new release applies migration 7: the highest version stays 10.
	d.Start = func(ctx context.Context) error {
		if h.read(h.bin) == "NEW" {
			set = "11:bbbb"
			h.write(h.liveDB, "db-v10-plus-7")
		}
		return start(ctx)
	}
	a, err := Apply(context.Background(), d, req())
	if a.Outcome != OutcomeRolledBack || !a.DatabaseRestored || h.restored != 1 {
		t.Fatalf("outcome %s restored %v (%d) err %v", a.Outcome, a.DatabaseRestored, h.restored, err)
	}
	if got := h.read(h.liveDB); got != "db-v10" {
		t.Fatalf("db = %s, want the snapshot back", got)
	}
}

func TestRestoreRefusesWhenSchemaUnreadable(t *testing.T) {
	h := newFakeHost(t)
	d := h.deps()
	d.DBSchema = func(context.Context) (int, error) { return -1, errors.New("database is locked") }
	rp := NewRestorePoints(h.dir)
	h.write(filepath.Join(h.dir, "old-bin"), "OLD")
	if _, err := rp.Create(RestorePoint{ID: "rp-1", Version: "v0.4.0", Schema: 10, CreatedAt: time.Now()}, h.liveDB, filepath.Join(h.dir, "old-bin"), ""); err != nil {
		t.Fatal(err)
	}
	h.write(h.bin, "NEW")
	h.write(h.liveDB, "db-live")
	_, err := RestoreFromPoint(context.Background(), d, rp, "rp-1", "rp-att", "tester", "v0.5.0")
	if !errors.Is(err, ErrSchemaUnreadable) {
		t.Fatalf("err = %v, want ErrSchemaUnreadable", err)
	}
	if h.read(h.bin) != "NEW" || h.read(h.liveDB) != "db-live" || h.restored != 0 || h.stops != 0 {
		t.Fatalf("restore touched the host: binary %q db %q restores %d stops %d", h.read(h.bin), h.read(h.liveDB), h.restored, h.stops)
	}
}
