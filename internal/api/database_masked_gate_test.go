package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/store"
)

func TestMaskedCopyInFlightIsDue(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-3 * time.Hour).Format(time.RFC3339)
	p := store.DuePolicy{InFlightTimeout: time.Hour}
	for _, s := range []string{dbbranch.StateCloning, dbbranch.StateMasking, dbbranch.StateResetting} {
		if !store.BranchDue(store.DatabaseBranch{State: s, UpdatedAt: old}, now, p) {
			t.Errorf("%s: want due", s)
		}
		if store.BranchDue(store.DatabaseBranch{State: s, UpdatedAt: now.Format(time.RFC3339)}, now, p) {
			t.Errorf("%s: a fresh row must not be due", s)
		}
	}
}

func TestRefreshCopyCannotBeLinkedOrChangedInBulk(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, n := range []string{"src", "refresh-0123456789ab"} {
		if err := db.CreateDesiredDatabase(ctx, store.DesiredDatabase{Name: n, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	// A finished full copy: no other rule keeps it out of reach.
	if err := db.CreateDatabaseBranch(ctx, store.DatabaseBranch{
		ID: "c1", DatabaseName: "refresh-0123456789ab", ParentName: "src", RootName: "src", Mode: dbbranch.ModeFull, Source: "live", SourceRef: refreshCopyRef + "b1",
		State: dbbranch.StateReady, BranchedAt: now, CreatedBy: "t", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{"PUT", "/api/v1/apps/web/database", `{"database_name":"refresh-0123456789ab"}`},
		{"POST", "/api/v1/apps/web/connections", `{"database":"refresh-0123456789ab"}`},
	} {
		if w := branchDo(t, rt, cookie, c[0], c[1], c[2]); w.Code != http.StatusBadRequest {
			t.Errorf("%s %s = %d %s", c[0], c[1], w.Code, w.Body)
		}
	}
	w := branchDo(t, rt, cookie, "POST", "/api/v1/databases/bulk", `{"action":"stop","names":["refresh-0123456789ab"],"confirm_count":1}`)
	if w.Code != http.StatusMultiStatus || !strings.Contains(w.Body.String(), `"status":"`+bulkStatusDenied+`"`) {
		t.Errorf("bulk stop = %d %s", w.Code, w.Body)
	}
	if d, err := db.GetDesiredDatabase(ctx, "refresh-0123456789ab"); err != nil || d.Suspended {
		t.Errorf("copy after a bulk stop = %+v %v", d, err)
	}
}

func TestUnfinishedMaskedCopyRefusedAsRef(t *testing.T) {
	rt, db, cookie, _ := newLiveBranchRouter(t)
	now := time.Now().UTC().Format(time.RFC3339)
	for _, n := range []string{"src", "copy"} {
		if err := db.CreateDesiredDatabase(context.Background(), store.DesiredDatabase{Name: n, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CreateDatabaseBranch(context.Background(), store.DatabaseBranch{
		ID: "b1", DatabaseName: "copy", ParentName: "src", RootName: "src", Mode: dbbranch.ModeAnonymized, Source: "backup",
		State: dbbranch.StateMasking, BranchedAt: now, CreatedBy: "t", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	ok, err := rt.refAllowed(context.Background(), &refCaller{abilities: []string{AbilityRoot}}, AbilityRead, databaseRef("copy"))
	if err != nil || ok {
		t.Fatalf("unfinished copy: allowed=%v err=%v", ok, err)
	}
	for _, c := range [][2]string{{"POST", "/api/v1/databases/copy/query"}, {"GET", "/api/v1/databases/copy/tunnel"}, {"POST", "/api/v1/databases/copy/branches"}, {"PATCH", "/api/v2/databases/copy"}} {
		if w := branchDo(t, rt, cookie, c[0], c[1], "{}"); w.Code != 409 {
			t.Errorf("%s %s = %d %s", c[0], c[1], w.Code, w.Body)
		}
	}
	rt.SweepInFlightBranches(context.Background())
	b, err := db.GetDatabaseBranch(context.Background(), "copy")
	if err != nil || b.State != dbbranch.StateFailed {
		t.Fatalf("fresh masked row after boot sweep: state=%q err=%v", b.State, err)
	}
}
