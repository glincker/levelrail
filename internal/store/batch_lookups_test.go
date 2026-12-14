package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestListPolicyIDsForPrincipalsMatchesPerRow(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, p := range []Policy{testPolicy("pol_b", "b-name"), testPolicy("pol_a", "z-name")} {
		if err := db.SavePolicy(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for i, a := range [][2]string{{"pol_a", "u1"}, {"pol_b", "u1"}, {"pol_b", "u2"}} {
		if err := db.AttachPolicy(ctx, "att_"+string(rune('a'+i)), a[0], PrincipalTypeUser, a[1]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListPolicyIDsForPrincipals(ctx, PrincipalTypeUser, []string{"u1", "u2", "u3"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"u1": {"pol_b", "pol_a"}, "u2": {"pol_b"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestEnvironmentRefsOfAppsMatchesPerRow(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedListApps(t, db, 3)
	got, err := db.EnvironmentRefsOfApps(ctx, []string{"app-0000", "app-0001", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	one, err := db.EnvironmentOfApp(ctx, "app-0000")
	if err != nil || one == nil {
		t.Fatalf("single: %v %v", one, err)
	}
	if len(got) != 1 || got["app-0000"] == nil || *got["app-0000"] != *one {
		t.Fatalf("got %+v want only app-0000 = %+v", got, one)
	}
}

func TestListPipelineJobsForRunsMatchesPerRun(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	p, err := db.SavePipeline(ctx, Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: "a", Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2"} {
		if _, err := db.CreatePipelineRun(ctx, PipelineRun{ID: id, PipelineID: p.ID, AppName: "web", TriggerKind: "manual", Definition: "a", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		job := PipelineJob{ID: "j-" + id, RunID: id, Key: "t", DisplayName: "t", NeedsJSON: "[]", MatrixJSON: "{}", Status: PipelineStatusPending,
			Steps: []PipelineStep{{Index: 0, Name: "a", Kind: "run"}, {Index: 1, Name: "b", Kind: "run"}}}
		if err := db.CreatePipelineJobs(ctx, []PipelineJob{job}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListPipelineJobsForRuns(ctx, []string{"r1", "r2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2"} {
		want, err := db.ListPipelineJobs(ctx, id)
		if err != nil || !reflect.DeepEqual(got[id], want) {
			t.Fatalf("run %s: got %+v want %+v err %v", id, got[id], want, err)
		}
	}
}

func TestLatestBackupDrillsForDatabasesPicksNewest(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, r := range [][3]string{{"d1", "pg", "2026-01-01T00:00:00Z"}, {"d2", "pg", "2026-02-01T00:00:00Z"}, {"d3", "my", "2026-01-05T00:00:00Z"}} {
		if _, err := db.ExecContext(ctx, `INSERT INTO backup_drills (id, backup_history_id, resource_kind, database_name, status, started_at) VALUES (?, 'b', 'database', ?, 'passed', ?)`, r[0], r[1], r[2]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.LatestBackupDrillsForDatabases(ctx, []string{"pg", "my", "none"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["pg"].ID != "d2" || got["my"].ID != "d3" {
		t.Fatalf("got %+v", got)
	}
}
