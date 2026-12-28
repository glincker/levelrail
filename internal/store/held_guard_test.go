package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestWriteGuardBlocksEveryDesiredStateWrite(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "guard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	moved := WithWriteGuard(ctx, func(context.Context) error { return ErrHeldStateMoved })
	for name, write := range map[string]func() error{
		"save": func() error {
			return db.SaveDesiredService(moved, DesiredService{Name: "web", Image: "img:v2", Port: 3000})
		},
		"stop":    func() error { return db.UpdateServiceSuspended(moved, "web", true) },
		"restart": func() error { return db.RestartService(moved, "web") },
		"move":    func() error { return db.UpdateServiceNode(moved, "web", "node-2") },
		"delete":  func() error { return db.DeleteDesiredService(moved, "web") },
	} {
		if err := write(); !errors.Is(err, ErrHeldStateMoved) {
			t.Errorf("%s = %v, want ErrHeldStateMoved", name, err)
		}
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil || got.Image != "img:v1" || got.Suspended {
		t.Fatalf("app = %+v, %v, want untouched", got, err)
	}
}

func TestWriteGuardRechecksAfterAWriteAndRunsOnce(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "guard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	// The first check is followed by a write, so it cannot be trusted and must run again.
	guarded := WithWriteGuard(ctx, func(c context.Context) error {
		calls++
		if calls == 1 {
			return db.RestartService(c, "web")
		}
		return nil
	})
	if err := db.UpdateServiceSuspended(guarded, "web", true); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("checks = %d, want 2", calls)
	}
	if err := db.UpdateServiceSuspended(guarded, "web", false); err != nil || calls != 2 {
		t.Fatalf("second write = %v, checks = %d, want no further check", err, calls)
	}
}

func TestCarriedAndSpentWriteGuards(t *testing.T) {
	ctx := context.Background()
	calls := 0
	guarded := WithWriteGuard(ctx, func(context.Context) error { calls++; return ErrHeldStateMoved })
	detached := CarryWriteGuard(guarded)(context.Background())
	if err := CheckWriteGuard(detached); !errors.Is(err, ErrHeldStateMoved) {
		t.Fatalf("detached check = %v, want the carried guard", err)
	}
	if err := SpendWriteGuard(detached); !errors.Is(err, ErrHeldStateMoved) || pendingWriteGuard(guarded) == nil {
		t.Fatalf("a failed spend = %v, must leave the guard armed", err)
	}
	ok := WithWriteGuard(ctx, func(context.Context) error { calls++; return nil })
	before := calls
	if err := SpendWriteGuard(ok); err != nil || CheckWriteGuard(ok) != nil || calls != before+1 {
		t.Fatalf("spend = %v after %d checks, want one check then disarmed", err, calls-before)
	}
}
