package store

import (
	"context"
	"testing"
	"time"
)

func TestProjectArtifactRetentionRoundTrip(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	p := Project{ID: "p1", Name: "web", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := db.SaveProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, own, err := db.GetProjectArtifactRetention(ctx, p.ID); err != nil || own {
		t.Fatalf("fresh project own = %v, %v", own, err)
	}
	if err := db.SetProjectArtifactRetention(ctx, ProjectArtifactRetention{ProjectID: p.ID, KeepRuns: 5, KeepDays: 14}); err != nil {
		t.Fatal(err)
	}
	got, own, err := db.GetProjectArtifactRetention(ctx, p.ID)
	if err != nil || !own || got.KeepRuns != 5 || got.KeepDays != 14 {
		t.Fatalf("got %+v own=%v err=%v", got, own, err)
	}
	if all, _ := db.ListProjectArtifactRetention(ctx); len(all) != 1 {
		t.Fatalf("list = %v", all)
	}
	if err := db.DeleteProjectArtifactRetention(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, own, _ := db.GetProjectArtifactRetention(ctx, p.ID); own {
		t.Fatal("limits survived delete")
	}
}
