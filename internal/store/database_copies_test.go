package store

import (
	"context"
	"errors"
	"testing"
)

func TestDatabaseCopiesAndFence(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "orders", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if f, err := db.GetDatabaseFence(ctx, "orders"); f != nil || err != nil {
		t.Fatalf("fence without copies = %+v, %v", f, err)
	}
	if err := db.AddDatabaseCopy(ctx, "orders", "a", "node-b", "a"); !errors.Is(err, ErrDatabaseCopyConflict) {
		t.Fatalf("copy in the primary zone: %v", err)
	}
	if err := db.AddDatabaseCopy(ctx, "orders", "a", "node-b", "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddDatabaseCopy(ctx, "orders", "a", "node-c", "b"); !errors.Is(err, ErrDatabaseCopyConflict) {
		t.Fatalf("second copy in one zone: %v", err)
	}
	f, err := db.GetDatabaseFence(ctx, "orders")
	if err != nil || f.Epoch != 1 || f.PrimaryEpoch != 1 || !f.HasPrimary || f.Replicas != 1 || f.Incarnation == "" {
		t.Fatalf("fence = %+v, %v", f, err)
	}
	lag := int64(42)
	if err := db.SetDatabaseCopyStatus(ctx, "orders", "node-b", "ready", &lag); err != nil {
		t.Fatal(err)
	}
	copies, err := db.ListDatabaseCopies(ctx, "orders")
	if err != nil || len(copies) != 2 || copies[0].Role != DatabaseCopyPrimary || copies[1].LagBytes == nil || *copies[1].LagBytes != 42 {
		t.Fatalf("copies = %+v, %v", copies, err)
	}
	if err := db.DeleteDatabaseCopy(ctx, "orders", ""); !errors.Is(err, ErrDatabaseCopyIsPrimary) {
		t.Fatalf("delete primary: %v", err)
	}
	// Never promoted: dropping the last replica removes the fence.
	if err := db.DeleteDatabaseCopy(ctx, "orders", "node-b"); err != nil {
		t.Fatal(err)
	}
	if f, err := db.GetDatabaseFence(ctx, "orders"); f != nil || err != nil {
		t.Fatalf("fence after last replica = %+v, %v", f, err)
	}
	// A bumped epoch outlives the replicas.
	if err := db.AddDatabaseCopy(ctx, "orders", "a", "node-b", "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseNode(ctx, "orders", "node-z"); !errors.Is(err, ErrDatabaseHasCopies) {
		t.Fatalf("move with copies: %v", err)
	}
	if d, err := db.GetDesiredDatabase(ctx, "orders"); err != nil || !d.HasWriterFence {
		t.Fatalf("fenced mark = %+v, %v", d, err)
	}
	if _, err := db.BumpDatabaseFence(ctx, "orders", ""); !errors.Is(err, ErrDatabaseFenceUnproven) {
		t.Fatalf("bump without proof: %v", err)
	}
	if epoch, err := db.BumpDatabaseFence(ctx, "orders", FenceHolderStopped); err != nil || epoch != 2 {
		t.Fatalf("bump = %d, %v", epoch, err)
	}
	if err := db.DeleteDatabaseCopy(ctx, "orders", "node-b"); err != nil {
		t.Fatal(err)
	}
	if f, err := db.GetDatabaseFence(ctx, "orders"); err != nil || f == nil || f.Epoch != 2 || f.PrimaryEpoch != 1 {
		t.Fatalf("fence after bump = %+v, %v", f, err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "orders"); err != nil {
		t.Fatal(err)
	}
	if f, err := db.GetDatabaseFence(ctx, "orders"); f != nil || err != nil {
		t.Fatalf("fence after delete = %+v, %v", f, err)
	}
}

func TestDatabaseCopyMeshPortRelease(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		appNeeds bool
		want     int
	}{{"only-copies", false, 0}, {"shared-with-an-app", true, 25000}} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: tc.name, Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := db.AddDatabaseCopy(ctx, tc.name, "a", "node-b", "b"); err != nil {
			t.Fatal(err)
		}
		if err := db.EnsureDatabaseCopyMeshPort(ctx, tc.name, 25000, 25010); err != nil {
			t.Fatal(err)
		}
		if tc.appNeeds {
			if _, err := db.EnsureDatabaseMeshPort(ctx, tc.name, 25000, 25010); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.DeleteDatabaseCopy(ctx, tc.name, "node-b"); err != nil {
			t.Fatal(err)
		}
		if port, err := db.GetDatabaseMeshPort(ctx, tc.name); err != nil || (port == 0) != (tc.want == 0) {
			t.Errorf("%s: port after last copy = %d, %v", tc.name, port, err)
		}
	}
}
