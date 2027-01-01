package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func TestPruneAndDeleteTerminalRecordings(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	add := func(id string, age time.Duration, finished bool) {
		t.Helper()
		if err := db.CreateTerminalRecording(ctx, TerminalRecording{ID: id, AppName: "web", WrappedKey: []byte("k"), StartedAt: now.Add(-age)}); err != nil {
			t.Fatal(err)
		}
		if err := db.AddTerminalRecordingChunk(ctx, id, TerminalRecordingChunk{Sealed: bytes.Repeat([]byte("x"), 100)}); err != nil {
			t.Fatal(err)
		}
		if finished {
			if err := db.FinishTerminalRecording(ctx, id, TerminalRecordingComplete, 0, 0, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("expired", 48*time.Hour, true)
	add("live", 36*time.Hour, false)
	add("older", 2*time.Hour, true)
	add("newest", time.Hour, true)

	evicted, err := db.PruneTerminalRecordings(ctx, now.Add(-24*time.Hour), 200, 0, evictionEntry)
	if err != nil || len(evicted) != 1 || evicted[0].ID != "older" {
		t.Fatalf("Prune() = %+v, %v, want only older reported as evicted for size", evicted, err)
	}
	for id, want := range map[string]bool{"expired": false, "older": false, "live": true, "newest": true} {
		_, err := db.GetTerminalRecording(ctx, id)
		if got := err == nil; got != want {
			t.Errorf("%s kept = %v, want %v (%v)", id, got, want, err)
		}
	}

	if err := db.DeleteTerminalRecording(ctx, "newest"); err != nil {
		t.Fatal(err)
	}
	chunks, err := db.ListTerminalRecordingChunks(ctx, "newest", -1, 10)
	if err != nil || len(chunks) != 0 {
		t.Errorf("chunks after delete = %d, %v", len(chunks), err)
	}
	if err := db.DeleteTerminalRecording(ctx, "newest"); !errors.Is(err, ErrTerminalRecordingNotFound) {
		t.Errorf("second delete error = %v", err)
	}
}

func addTerminalRecording(t *testing.T, db *DB, r TerminalRecording, size int) {
	t.Helper()
	ctx := context.Background()
	if err := db.CreateTerminalRecording(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := db.AddTerminalRecordingChunk(ctx, r.ID, TerminalRecordingChunk{OffsetMS: 1500, Sealed: bytes.Repeat([]byte("x"), size)}); err != nil {
		t.Fatal(err)
	}
}

func TestPruneTerminalRecordings_OneAppCannotEvictAnother(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, r := range []TerminalRecording{
		{ID: "victim", AppName: "victim", Incarnation: "1", StartedAt: now.Add(-3 * time.Hour)},
		{ID: "previous-app", AppName: "noisy", Incarnation: "1", StartedAt: now.Add(-3 * time.Hour)},
		{ID: "noisy-old", AppName: "noisy", Incarnation: "2", StartedAt: now.Add(-2 * time.Hour)},
		{ID: "noisy-new", AppName: "noisy", Incarnation: "2", StartedAt: now.Add(-time.Hour)},
	} {
		r.WrappedKey = []byte("k")
		addTerminalRecording(t, db, r, 100)
		if err := db.FinishTerminalRecording(ctx, r.ID, TerminalRecordingComplete, 0, 0, now); err != nil {
			t.Fatal(err)
		}
	}
	evicted, err := db.PruneTerminalRecordings(ctx, time.Time{}, 150, 0, evictionEntry)
	if err != nil || len(evicted) != 1 || evicted[0].ID != "noisy-old" {
		t.Fatalf("Prune() = %+v, %v, want only noisy-old", evicted, err)
	}
}

func TestInterruptTerminalRecordingsEndsAtLastChunk(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	started := time.Date(2026, 1, 2, 3, 4, 5, 250_000_000, time.UTC)
	addTerminalRecording(t, db, TerminalRecording{ID: "open", AppName: "web", WrappedKey: []byte("k"), StartedAt: started}, 10)
	if err := db.InterruptTerminalRecordings(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetTerminalRecording(ctx, "open")
	if err != nil {
		t.Fatal(err)
	}
	if want := started.Add(1500 * time.Millisecond); got.State != TerminalRecordingInterrupted || !got.EndedAt.Equal(want) {
		t.Errorf("state = %q, ended at %v, want interrupted at %v", got.State, got.EndedAt, want)
	}
}

func TestRotateServiceDEKs_RewrapsTerminalRecordingKeys(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	addTerminalRecording(t, db, TerminalRecording{ID: "rec", AppName: "web", WrappedKey: []byte("v1"), StartedAt: time.Now()}, 10)
	if err := db.SaveServiceDEK(ctx, "web", []byte("web-v1")); err != nil {
		t.Fatal(err)
	}
	key := func() string {
		t.Helper()
		r, err := db.GetTerminalRecording(ctx, "rec")
		if err != nil {
			t.Fatal(err)
		}
		return string(r.WrappedKey)
	}

	wantErr := errors.New("simulated unwrap failure")
	if err := db.RotateServiceDEKs(ctx, func(name string, wrapped []byte) ([]byte, error) {
		if name == "terminal recording rec" {
			return nil, wantErr
		}
		return append(wrapped, "-v2"...), nil
	}); !errors.Is(err, wantErr) {
		t.Fatalf("rotation error = %v, want %v", err, wantErr)
	}
	dek, err := db.GetServiceDEK(ctx, "web")
	if err != nil || string(dek) != "web-v1" || key() != "v1" {
		t.Errorf("failed rotation left service key %q (%v), recording key %q", dek, err, key())
	}

	if err := db.RotateServiceDEKs(ctx, func(_ string, wrapped []byte) ([]byte, error) {
		return append(wrapped, "-v2"...), nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := key(); got != "v1-v2" {
		t.Errorf("recording key after rotation = %q", got)
	}
}

func TestPruneTerminalRecordings_TotalCapTakesFromTheLargestApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, r := range []struct {
		id, app string
		age     time.Duration
		size    int
		live    bool
	}{
		{"small-oldest", "small", 9 * time.Hour, 100, false},
		{"big-live", "big", 8 * time.Hour, 100, true},
		{"big-old", "big", 3 * time.Hour, 100, false},
		{"big-mid", "big", 2 * time.Hour, 100, false},
		{"big-new", "big", time.Hour, 100, false},
	} {
		addTerminalRecording(t, db, TerminalRecording{ID: r.id, AppName: r.app, Incarnation: "1", WrappedKey: []byte("k"), StartedAt: now.Add(-r.age)}, r.size)
		if r.live {
			continue
		}
		if err := db.FinishTerminalRecording(ctx, r.id, TerminalRecordingComplete, 0, 0, now); err != nil {
			t.Fatal(err)
		}
	}
	// No per app cap: the total must hold on its own.
	evicted, err := db.PruneTerminalRecordings(ctx, time.Time{}, 0, 350, evictionEntry)
	if err != nil || len(evicted) != 2 || evicted[0].ID != "big-old" || evicted[1].ID != "big-mid" {
		t.Fatalf("Prune() = %+v, %v, want big-old then big-mid", evicted, err)
	}
	// Even an unreachable cap leaves the live recording alone.
	if _, err := db.PruneTerminalRecordings(ctx, time.Time{}, 0, 1, evictionEntry); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := db.QueryRowContext(ctx, `SELECT group_concat(id) FROM terminal_recordings`).Scan(&left); err != nil || left != "big-live" {
		t.Fatalf("left = %q, %v, want only big-live", left, err)
	}
}

func evictionEntry(r TerminalRecording) (AuditEntry, error) {
	return AuditEntry{ID: "evicted-" + r.ID, ActorType: "system", Action: "test.evicted", CreatedAt: FormatAuditTime(time.Now())}, nil
}

func TestPruneTerminalRecordings_KeepsWhatItCannotAudit(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	addTerminalRecording(t, db, TerminalRecording{ID: "rec", AppName: "web", WrappedKey: []byte("k"), StartedAt: time.Now()}, 100)
	if err := db.FinishTerminalRecording(ctx, "rec", TerminalRecordingComplete, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A taken entry id makes the audit insert fail after the delete ran.
	taken, _ := evictionEntry(TerminalRecording{ID: "rec"})
	if err := db.SaveAuditEntry(ctx, taken); err != nil {
		t.Fatal(err)
	}
	for name, audit := range map[string]func(TerminalRecording) (AuditEntry, error){
		"insert fails": evictionEntry,
		"build fails":  func(TerminalRecording) (AuditEntry, error) { return AuditEntry{}, errors.New("no entry") },
	} {
		if evicted, err := db.PruneTerminalRecordings(ctx, time.Time{}, 50, 0, audit); err == nil || len(evicted) != 0 {
			t.Errorf("%s: Prune() = %+v, %v, want an error and nothing evicted", name, evicted, err)
		}
		chunks, err := db.ListTerminalRecordingChunks(ctx, "rec", -1, 10)
		if err != nil || len(chunks) != 1 {
			t.Errorf("%s: chunks = %d, %v, want the recording kept", name, len(chunks), err)
		}
	}
}

func TestTerminalRecordingsUpgradeFromEarlyTable(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	for _, q := range []string{
		`DROP INDEX terminal_recordings_app`,
		`ALTER TABLE terminal_recordings DROP COLUMN command`,
		`ALTER TABLE terminal_recordings DROP COLUMN wrapped_key`,
		`CREATE INDEX terminal_recordings_app ON terminal_recordings (app_name, started_at)`,
		`INSERT INTO terminal_recordings (id, app_name, started_at) VALUES ('old', 'web', '2026-01-01T00:00:00.000000000Z')`,
		`DELETE FROM schema_migrations WHERE version = 4760`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version == 4760 {
			if err := db.applyMigration(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.CreateTerminalRecording(ctx, TerminalRecording{ID: "new", AppName: "web", Command: "sh", WrappedKey: []byte("k"), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetTerminalRecording(ctx, "old"); err != nil {
		t.Fatalf("old row: %v", err)
	}
}
