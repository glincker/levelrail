package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestImageJobs(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	for _, id := range []string{"p1", "p2"} {
		if err := db.SaveProject(ctx, Project{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(project string, n int, finished string) {
		t.Helper()
		j := ImageJob{ID: fmt.Sprintf("%s-%d", project, n), ProjectID: project, Image: "alpine", ImageRef: "alpine@sha256:x", EnvNames: []string{"A"},
			Status: ImageJobRunning, CreatedAt: fmt.Sprintf("2026-10-01T00:00:0%d.000Z", n), FinishedAt: finished}
		if err := db.CreateImageJob(ctx, j, 2); err != nil {
			t.Fatal(err)
		}
	}
	const done = "2026-10-02T00:00:00.000Z"
	// The oldest run is still open, so pruning keeps it although it is past the limit.
	add("p1", 1, "")
	add("p1", 2, done)
	add("p1", 3, done)
	add("p1", 4, done)
	add("p2", 1, done)
	ids := func(project string) (out []string) {
		t.Helper()
		rows, err := db.ListImageJobs(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	if got := ids("p1"); !slices.Equal(got, []string{"p1-4", "p1-3", "p1-1"}) {
		t.Fatalf("after prune = %v", got)
	}

	code := 3
	j, err := db.GetImageJob(ctx, "p1", "p1-1")
	if err != nil {
		t.Fatal(err)
	}
	j.Status, j.ExitCode, j.Output, j.OutputStart, j.FinishedAt = ImageJobFailed, &code, "boom\n", 9, done
	if err := db.UpdateImageJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetImageJob(ctx, "p1", "p1-1")
	if err != nil || got.Output != "boom\n" || got.OutputStart != 9 || got.ExitCode == nil || *got.ExitCode != 3 || !slices.Equal(got.EnvNames, []string{"A"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := db.UpdateImageJob(ctx, j); !errors.Is(err, ErrImageJobNotFound) {
		t.Fatalf("a finished job was changed: %v", err)
	}
	if _, err := db.GetImageJob(ctx, "p2", "p1-1"); !errors.Is(err, ErrImageJobNotFound) {
		t.Fatalf("a job was readable through another project: %v", err)
	}
	if err := db.DeleteProject(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if len(ids("p1")) != 0 || len(ids("p2")) != 1 {
		t.Fatalf("after project delete: p1 %v, p2 %v", ids("p1"), ids("p2"))
	}
}
