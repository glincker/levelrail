package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQueryWatchDeleteIsOwnerScoped(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	w, err := db.SaveDatabaseQueryWatch(ctx, DatabaseQueryWatch{
		DatabaseName: "shop", SavedQueryID: "sq_1", PrincipalType: PrincipalTypeUser, PrincipalID: "alice",
		Interval: time.Minute, Comparator: "above", Threshold: 3, Enabled: true,
	})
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
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if n, err := db.CountDatabaseQueryWatches(ctx, "shop"); err != nil || n != 0 {
		t.Fatalf("watches after delete = %d, err = %v, want 0", n, err)
	}
}
