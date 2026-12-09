package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestQueryWatchDeleteIsOwnerScoped(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db, "shop")
	w, err := db.SaveDatabaseQueryWatch(ctx, DatabaseQueryWatch{
		DatabaseName: "shop", SavedQueryID: "sq_1", PrincipalType: PrincipalTypeUser, PrincipalID: "alice",
		Interval: time.Minute, Comparator: "above", Threshold: 3, Enabled: true,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDatabaseQueryWatch(ctx, "shop", w.SavedQueryID, PrincipalTypeUser, "mallory"); !errors.Is(err, ErrQueryWatchNotFound) {
		t.Fatalf("another principal deleted the watch: %v", err)
	}
	if err := db.DeleteDatabaseQueryWatch(ctx, "shop", w.SavedQueryID, "", ""); err != nil {
		t.Fatalf("an empty owner means any owner, got %v", err)
	}
}

func TestDeleteDesiredDatabaseDropsItsWatches(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "shop", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveDatabaseQueryWatch(ctx, DatabaseQueryWatch{
		DatabaseName: "shop", SavedQueryID: "sq_1", PrincipalType: PrincipalTypeUser, PrincipalID: "alice",
		Interval: time.Minute, Comparator: "above", Enabled: true,
	}, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if n, err := db.CountDatabaseQueryWatches(ctx, "shop"); err != nil || n != 0 {
		t.Fatalf("watches after delete = %d, err = %v, want 0", n, err)
	}
}

func seedWatchDatabase(t *testing.T, db *DB, name string) {
	t.Helper()
	if err := db.SaveDesiredDatabase(context.Background(), DesiredDatabase{Name: name, Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
}

func saveWatchFor(t *testing.T, db *DB, database, query string, threshold float64, capPerDB int) (DatabaseQueryWatch, error) {
	t.Helper()
	return db.SaveDatabaseQueryWatch(context.Background(), DatabaseQueryWatch{
		DatabaseName: database, SavedQueryID: query, PrincipalType: PrincipalTypeUser, PrincipalID: "alice",
		Interval: time.Minute, Comparator: "above", Threshold: threshold, Enabled: true,
	}, capPerDB)
}

func TestRecordQueryWatchRunRejectsOlderSettingsVersion(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db, "shop")
	old, err := saveWatchFor(t, db, "shop", "sq_1", 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := saveWatchFor(t, db, "shop", "sq_1", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if updated.SettingsVersion != old.SettingsVersion+1 {
		t.Fatalf("version = %d, want %d", updated.SettingsVersion, old.SettingsVersion+1)
	}
	v := 7.0
	applied, err := db.RecordDatabaseQueryWatchRun(ctx, old.ID, old.SettingsVersion, QueryWatchFiring, &v, "", time.Now())
	if err != nil || applied {
		t.Fatalf("stale run applied = %v, err = %v, want dropped", applied, err)
	}
	got, _ := db.GetDatabaseQueryWatch(ctx, "sq_1")
	if got.State != QueryWatchPending || got.LastValue != nil {
		t.Fatalf("stale run changed the watch: state %q value %v", got.State, got.LastValue)
	}
	applied, err = db.RecordDatabaseQueryWatchRun(ctx, updated.ID, updated.SettingsVersion, QueryWatchOK, &v, "", time.Now())
	if err != nil || !applied {
		t.Fatalf("current run applied = %v, err = %v, want applied", applied, err)
	}
}

func TestSaveQueryWatchHonoursCapAndDeletion(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := saveWatchFor(t, db, "ghost", "sq_x", 1, 5); !errors.Is(err, ErrDatabaseNotFound) {
		t.Fatalf("watch on a missing database: %v, want ErrDatabaseNotFound", err)
	}
	seedWatchDatabase(t, db, "shop")
	var wg sync.WaitGroup
	results := make([]error, 6)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, results[i] = saveWatchFor(t, db, "shop", fmt.Sprintf("sq_%d", i), 1, 2)
		}()
	}
	wg.Wait()
	saved := 0
	for _, err := range results {
		switch {
		case err == nil:
			saved++
		case !errors.Is(err, ErrQueryWatchLimit):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if n, _ := db.CountDatabaseQueryWatches(ctx, "shop"); n != 2 || saved != 2 {
		t.Fatalf("saved %d, stored %d, want 2 within the cap", saved, n)
	}
	if _, err := saveWatchFor(t, db, "shop", "sq_0", 9, 2); err != nil && !errors.Is(err, ErrQueryWatchLimit) {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := saveWatchFor(t, db, "shop", "sq_late", 1, 5); !errors.Is(err, ErrDatabaseNotFound) {
		t.Fatalf("watch after deletion: %v, want ErrDatabaseNotFound", err)
	}
}
