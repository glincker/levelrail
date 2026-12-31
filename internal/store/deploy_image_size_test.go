package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestDeployImageSizes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	deploy := func(i int, id, image, status string, bytes int64) {
		t.Helper()
		at := base.Add(time.Duration(i) * time.Hour)
		if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: id, ServiceName: "web", Image: image, Status: DeployAttemptStatusRunning, StartedAt: at}); err != nil {
			t.Fatalf("save %s: %v", id, err)
		}
		if bytes > 0 {
			if _, err := db.ExecContext(ctx, `INSERT INTO build_runs (app_name, tag, started_at, duration_ms, queue_wait_ms, status, cached_steps, total_steps, error, node_id, runner_reason, platform, image_bytes, peak_memory_mb)
				VALUES ('web', ?, ?, 0, 0, 'success', 0, 0, '', '', '', '', ?, 0)`, image, at.Format(time.RFC3339Nano), bytes); err != nil {
				t.Fatalf("build run: %v", err)
			}
		}
		if err := db.FinishDeployAttempt(ctx, id, status, at.Add(time.Minute), ""); err != nil {
			t.Fatalf("finish %s: %v", id, err)
		}
	}
	deploy(1, "d1", "web:1", DeployAttemptStatusSucceeded, 180)
	deploy(2, "d2", "web:2", DeployAttemptStatusFailed, 500)
	deploy(3, "d3", "web:3", DeployAttemptStatusSucceeded, 900)
	deploy(4, "d4", "registry/web:4", DeployAttemptStatusSucceeded, 0)
	if _, err := db.ExecContext(ctx, `DELETE FROM build_runs`); err != nil {
		t.Fatalf("prune build runs: %v", err)
	}
	deploy(5, "d5", "web:1", DeployAttemptStatusSucceeded, 0)

	history, err := db.ListDeployImageSizes(ctx, "web", 10)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	var listed []string
	for _, p := range history {
		if p.Bytes <= 0 {
			t.Errorf("%s listed with unknown size", p.DeployID)
		}
		listed = append(listed, p.DeployID)
	}
	if want := []string{"d5", "d3", "d1"}; !slices.Equal(listed, want) {
		t.Errorf("history = %v, want %v (d2 failed, d4 unknown size)", listed, want)
	}
	if other, err := db.ListDeployImageSizes(ctx, "api", 10); err != nil || len(other) != 0 {
		t.Errorf("history of another app = %+v, %v", other, err)
	}

	for id, want := range map[string]DeployImageSizes{
		"d1": {Bytes: 180},
		"d3": {Bytes: 900, PreviousBytes: 180, PreviousDeployID: "d1"},
		"d4": {PreviousBytes: 900, PreviousDeployID: "d3"},
		"d5": {Bytes: 180, PreviousDeployID: "d4"},
	} {
		got, err := db.DeployImageSizes(ctx, id)
		if err != nil || got != want {
			t.Errorf("DeployImageSizes(%s) = %+v, %v; want %+v", id, got, err, want)
		}
	}
}
