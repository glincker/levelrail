package api

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestMissedLogsRow(t *testing.T) {
	t.Parallel()
	if _, ok := missedLogsRow("web", nil); ok {
		t.Fatal("no holes must raise nothing")
	}
	it, ok := missedLogsRow("web", []telemetry.DrainGap{{Lines: 2}, {Lines: 3}})
	if !ok || it.ID != "log_drain_missed:web" || it.Params["lines"] != "5" {
		t.Fatalf("item = %+v", it)
	}
}

func TestMissedLogsGone(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	ctx := context.Background()
	created := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web", CreatedAt: created, UpdatedAt: created}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 8080, AppID: "web"}); err != nil {
		t.Fatal(err)
	}
	logs, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })
	at := time.Now().Add(-time.Hour)
	if err := logs.WriteLogBatch(ctx, []telemetry.LogEntry{{ResourceID: "service:web", ContainerID: "c", Stream: "stdout", Timestamp: at, Message: "hello"}}); err != nil {
		t.Fatal(err)
	}
	resender := telemetry.NewDrainResender(ctx, nil, logs, nil)
	gap := func(at time.Time) []telemetry.DrainGap {
		return []telemetry.DrainGap{{From: at.Add(-time.Minute), To: at.Add(time.Minute), Lines: 1}}
	}
	if rt.missedLogsGone(ctx, resender, "web", gap(at)) {
		t.Error("stored lines reported gone")
	}
	if !rt.missedLogsGone(ctx, resender, "web", gap(at.Add(30*time.Minute))) {
		t.Error("trimmed lines reported as still stored")
	}
	if rt.missedLogsGone(ctx, resender, "unknown", gap(at)) {
		t.Error("a failed lookup must keep the item")
	}
}
