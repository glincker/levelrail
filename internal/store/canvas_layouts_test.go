package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCanvasLayoutStore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := "2026-12-17T00:00:00Z"
	var fk int
	if err := db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, %v; the cascades below need it on", fk, err)
	}
	for _, id := range []string{"p1", "p2"} {
		if err := db.SaveProject(ctx, Project{ID: id, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"ua", "ub"} {
		if err := db.CreateUser(ctx, User{ID: id, Email: id + "@example.com", DisplayName: id, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	all := func(string) bool { return true }
	merge := func(user, project, view string, m CanvasLayoutMerge) CanvasLayout {
		t.Helper()
		if m.MaxNodes == 0 {
			m.MaxNodes, m.MaxBytes = 10, 4096
		}
		m.Now = now
		l, err := db.MergeCanvasLayout(ctx, user, project, view, m)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	merge("ua", "p1", "architecture", CanvasLayoutMerge{Set: map[string]CanvasPoint{"app:web": {X: 1.26, Y: -3}, "app:api": {X: 5, Y: 5}}, Keep: all})
	got := merge("ua", "p1", "architecture", CanvasLayoutMerge{Set: map[string]CanvasPoint{"database:db": {X: 9, Y: 9}}, Remove: []string{"app:api"}, Keep: all})
	if len(got.Positions) != 2 || got.Positions["app:web"] != (CanvasPoint{X: 1.3, Y: -3}) {
		t.Fatalf("merge = %+v", got.Positions)
	}
	// Keep prunes stored ids that left the caller's graph.
	got = merge("ua", "p1", "architecture", CanvasLayoutMerge{Keep: func(id string) bool { return id == "app:web" }})
	if len(got.Positions) != 1 {
		t.Fatalf("prune = %+v", got.Positions)
	}
	if _, err := db.MergeCanvasLayout(ctx, "ua", "p1", "architecture", CanvasLayoutMerge{
		Set: map[string]CanvasPoint{"app:a": {}, "app:b": {}}, Keep: all, MaxNodes: 2, MaxBytes: 4096, Now: now,
	}); !errors.Is(err, ErrCanvasLayoutTooLarge) {
		t.Fatalf("node cap = %v", err)
	}
	if _, err := db.MergeCanvasLayout(ctx, "ua", "p1", "architecture", CanvasLayoutMerge{
		Set: map[string]CanvasPoint{"app:a": {}}, Keep: all, MaxNodes: 10, MaxBytes: 20, Now: now,
	}); !errors.Is(err, ErrCanvasLayoutTooLarge) {
		t.Fatalf("byte cap = %v", err)
	}
	if l, _, _ := db.GetCanvasLayout(ctx, "ua", "p1", "architecture"); len(l.Positions) != 1 {
		t.Fatalf("a refused merge wrote: %+v", l.Positions)
	}
	if _, found, _ := db.GetCanvasLayout(ctx, "ub", "p1", "architecture"); found {
		t.Fatal("user b reads user a's layout")
	}
	if _, found, _ := db.GetCanvasLayout(ctx, "ua", "p1", "other"); found {
		t.Fatal("views are not isolated")
	}
	merge("ub", "p2", "architecture", CanvasLayoutMerge{Set: map[string]CanvasPoint{"app:x": {}}, Keep: all})
	if err := db.DeleteProject(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := db.GetCanvasLayout(ctx, "ua", "p1", "architecture"); found {
		t.Fatal("project delete left the layout")
	}
	if err := db.DeleteUser(ctx, "ub"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := db.GetCanvasLayout(ctx, "ub", "p2", "architecture"); found {
		t.Fatal("user delete left the layout")
	}
}
