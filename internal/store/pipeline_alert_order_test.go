package store

import (
	"context"
	"testing"
	"time"
)

func TestLastAlertPipelineRunAtWithinOneSecond(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	later := base.Add(500 * time.Millisecond)
	if _, err := db.SavePipeline(ctx, Pipeline{ID: "p", AppName: "web", Name: "ci", YAML: "version: 1", CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
	// "05Z" sorts after "05.5Z" as text, although it is earlier.
	for i, at := range []time.Time{base, later} {
		if _, err := db.ExecContext(ctx, `INSERT INTO pipeline_runs (id, pipeline_id, app_name, number, trigger_kind, trigger_payload, created_at, status, definition)
			VALUES (?, 'p', 'web', ?, 'alert', '{"rule_id":"r"}', ?, 'succeeded', '')`, at.String(), i+1, at.Format(time.RFC3339Nano)); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := db.LastAlertPipelineRunAt(ctx, "p", "r")
	if err != nil || !ok || !got.Equal(later) {
		t.Fatalf("got %v %v %v, want %v", got, ok, err, later)
	}
}
