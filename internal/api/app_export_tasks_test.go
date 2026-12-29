package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestExportInput_WarnsAboutScheduledTasks(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "nginx:1"}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	warned := func() bool {
		return strings.Contains(strings.Join(rt.exportInput(ctx, "web", []store.DesiredService{svc})[0].Unsupported, "\n"), "scheduled task")
	}
	if warned() {
		t.Fatal("warned with no scheduled task")
	}
	now := time.Now()
	if err := db.SaveScheduledTask(ctx, store.ScheduledTask{ID: "st_1", ServiceName: "web", Command: []string{"true"}, Schedule: "0 3 * * *", Enabled: true, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if !warned() {
		t.Fatal("export does not say the scheduled task is left out")
	}
}
