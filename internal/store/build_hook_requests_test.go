package store

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestBuildHookRequestRetentionAndCleanup(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := db.CreateBuildHook(ctx, BuildHook{ID: "bh_1", ServiceName: "web", Name: "ci", TokenHash: "h", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		r := BuildHookRequest{ID: "r" + strconv.Itoa(i), HookID: "bh_1", ServiceName: "web", ReceivedAt: at, Outcome: BuildHookRequestAccepted}
		if err := db.RecordBuildHookRequest(ctx, r, 2); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListBuildHookRequests(ctx, "bh_1")
	if err != nil || len(got) != 2 || got[0].ID != "r3" || got[1].ID != "r2" {
		t.Fatalf("list = %+v, %v; want r3 then r2", got, err)
	}
	if _, err := db.GetBuildHookRequest(ctx, "bh_other", "r3"); !errors.Is(err, ErrBuildHookRequestNotFound) {
		t.Fatalf("other hook get = %v, want not found", err)
	}
	if err := db.DeleteBuildHook(ctx, "web", "bh_1"); err != nil {
		t.Fatal(err)
	}
	if got, err = db.ListBuildHookRequests(ctx, "bh_1"); err != nil || len(got) != 0 {
		t.Fatalf("after revoke = %+v, %v; want none", got, err)
	}
}

// A revoke that cannot drop the history must keep both, never leave history without its hook.
func TestDeleteBuildHookIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	for name, del := range map[string]func(*DB) error{
		"one hook":  func(db *DB) error { return db.DeleteBuildHook(ctx, "web", "bh_1") },
		"whole app": func(db *DB) error { return db.DeleteBuildHooksForService(ctx, "web") },
	} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
			for _, h := range []BuildHook{{ID: "bh_1", ServiceName: "web"}, {ID: "bh_2", ServiceName: "other"}} {
				h.Name, h.TokenHash, h.CreatedAt = "ci", "hash-"+h.ID, at
				if err := db.CreateBuildHook(ctx, h); err != nil {
					t.Fatal(err)
				}
				if err := db.RecordBuildHookRequest(ctx, BuildHookRequest{ID: "r_" + h.ID, HookID: h.ID, ServiceName: h.ServiceName, ReceivedAt: at, Outcome: BuildHookRequestAccepted}, 5); err != nil {
					t.Fatal(err)
				}
			}
			rows := func(hookID string) [2]int {
				t.Helper()
				reqs, err := db.ListBuildHookRequests(ctx, hookID)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.GetBuildHook(ctx, hookID)
				if errors.Is(err, ErrBuildHookNotFound) {
					return [2]int{0, len(reqs)}
				}
				if err != nil {
					t.Fatal(err)
				}
				return [2]int{1, len(reqs)}
			}
			if _, err := db.ExecContext(ctx, `CREATE TRIGGER block_history BEFORE DELETE ON build_hook_requests BEGIN SELECT RAISE(ABORT, 'disk error'); END`); err != nil {
				t.Fatal(err)
			}
			if err := del(db); err == nil {
				t.Fatal("delete reported success while the history stayed")
			}
			if got := rows("bh_1"); got != [2]int{1, 1} {
				t.Fatalf("hook and history after a failed delete = %v, want both kept", got)
			}
			if _, err := db.ExecContext(ctx, `DROP TRIGGER block_history`); err != nil {
				t.Fatal(err)
			}
			if err := del(db); err != nil {
				t.Fatal(err)
			}
			if got := rows("bh_1"); got != [2]int{0, 0} {
				t.Errorf("hook and history after delete = %v, want none", got)
			}
			if got := rows("bh_2"); got != [2]int{1, 1} {
				t.Errorf("another app's hook and history = %v, want both kept", got)
			}
		})
	}
}
