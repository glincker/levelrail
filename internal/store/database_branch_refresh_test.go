package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func seedRefreshBranch(t *testing.T, db *DB) {
	t.Helper()
	ctx := context.Background()
	for _, n := range []string{"shop", "shop-staging"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: n, Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CreateDatabaseBranch(ctx, DatabaseBranch{ID: "b1", DatabaseName: "shop-staging", ParentName: "shop", RootName: "shop",
		Mode: "anonymized", Source: "live", State: "ready", CreatedAt: "t", UpdatedAt: "t"}); err != nil {
		t.Fatal(err)
	}
}

func TestBranchRefreshClaimsOncePerOccurrenceAndNeverOverlaps(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedRefreshBranch(t, db)
	start := time.Now().UTC().Truncate(time.Second)
	s, err := db.SaveDatabaseBranchRefresh(ctx, DatabaseBranchRefresh{BranchID: "b1", PrincipalType: PrincipalTypeUser, PrincipalID: "alice",
		Cron: "0 3 * * *", Timezone: "UTC", Enabled: true, KnownColumns: []string{"public.users.email"}, LastDue: start})
	if err != nil {
		t.Fatal(err)
	}
	claim := func(by string, at time.Time) (DatabaseBranchRefreshRun, bool, error) {
		return db.ClaimDatabaseBranchRefreshRun(ctx, DatabaseBranchRefreshRun{BranchID: "b1", StartedBy: by, PrincipalType: PrincipalTypeUser,
			PrincipalID: "alice", DueAt: at, StartedAt: at, Status: BranchRefreshRunning}, 2)
	}
	due := start.Add(time.Hour)
	first, ok, err := claim(BranchRefreshBySchedule, due)
	if err != nil || !ok || first.Status != BranchRefreshRunning {
		t.Fatalf("first claim = %+v %v %v", first, ok, err)
	}
	if _, ok, err := claim(BranchRefreshBySchedule, due); ok || err != nil {
		t.Fatalf("one occurrence was claimed twice: %v %v", ok, err)
	}
	if r, ok, err := claim(BranchRefreshBySchedule, due.Add(time.Hour)); err != nil || !ok || r.Status != BranchRefreshSkipped || r.Reason == "" {
		t.Fatalf("overlapping claim = %+v %v %v, want skipped with a reason", r, ok, err)
	}
	if _, _, err := claim(BranchRefreshByHand, due); !errors.Is(err, ErrBranchRefreshRunning) {
		t.Fatalf("manual overlap = %v", err)
	}
	if n, err := db.InterruptDatabaseBranchRefreshRuns(ctx, due, []string{first.ID}); err != nil || n != 0 {
		t.Fatalf("a run of this process was interrupted: %d %v", n, err)
	}
	if n, err := db.InterruptDatabaseBranchRefreshRuns(ctx, due, nil); err != nil || n != 1 {
		t.Fatalf("stale runs closed = %d %v", n, err)
	}
	saved, err := db.SaveDatabaseBranchRefresh(ctx, s)
	if err != nil || !saved.LastDue.After(due) {
		t.Fatalf("saving again reopened a claimed occurrence: %+v %v", saved, err)
	}
	if err := db.PauseDatabaseBranchRefresh(ctx, s, "old check"); !errors.Is(err, ErrBranchRefreshNotFound) {
		t.Fatalf("a pause decided on an old read stopped a newer schedule: %v", err)
	}
	saved.NewColumns = []string{"public.users.phone"}
	if err := db.PauseDatabaseBranchRefresh(ctx, saved, "why"); err != nil {
		t.Fatal(err)
	}
	if p, err := db.GetDatabaseBranchRefresh(ctx, "b1"); err != nil || p.Enabled || !slices.Equal(p.KnownColumns, s.KnownColumns) || len(p.KnownColumns) != 1 || !slices.Equal(p.NewColumns, saved.NewColumns) {
		t.Fatalf("paused schedule = %+v %v", p, err)
	}
	if _, ok, err := claim(BranchRefreshBySchedule, due.Add(5*time.Hour)); ok || err != nil {
		t.Fatalf("a paused schedule was claimed: %v %v", ok, err)
	}
	if work, err := db.HasDatabaseBranchRefreshWork(ctx); err != nil || work {
		t.Fatalf("work = %v %v", work, err)
	}
}

func TestBranchRefreshGoesWithItsBranchAndRespectsProtection(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedRefreshBranch(t, db)
	if _, err := db.SaveDatabaseBranchRefresh(ctx, DatabaseBranchRefresh{BranchID: "gone", Cron: "0 3 * * *", Timezone: "UTC", LastDue: time.Now()}); !errors.Is(err, ErrDatabaseBranchNotFound) {
		t.Fatalf("schedule for a missing branch = %v", err)
	}
	if _, err := db.SaveDatabaseBranchRefresh(ctx, DatabaseBranchRefresh{BranchID: "b1", Cron: "0 3 * * *", Timezone: "UTC", Enabled: true, LastDue: time.Now()}); err != nil {
		t.Fatal(err)
	}
	from := DatabaseBranch{RulesetID: "rs2", RulesetVersion: 2, StateReason: "masked", SizeBytes: 9, BranchedAt: "now"}
	if err := db.MarkDatabaseBranchRefreshed(ctx, "b1", from, "now"); err != nil {
		t.Fatal(err)
	}
	if b, err := db.GetDatabaseBranch(ctx, "shop-staging"); err != nil || b.RulesetVersion != 2 || b.SizeBytes != 9 || b.ParentName != "shop" {
		t.Fatalf("branch = %+v %v", b, err)
	}
	if err := db.SetDatabaseBranchProtected(ctx, "b1", false, true, "now"); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkDatabaseBranchRefreshed(ctx, "b1", from, "now"); !errors.Is(err, ErrDatabaseBranchStateRace) {
		t.Fatalf("protected branch marked refreshed: %v", err)
	}
	if err := db.SetDatabaseBranchProtected(ctx, "b1", true, false, "now"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDatabaseBranch(ctx, "shop-staging"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetDatabaseBranchRefresh(ctx, "b1"); !errors.Is(err, ErrBranchRefreshNotFound) {
		t.Fatalf("schedule outlived its branch: %v", err)
	}
}
