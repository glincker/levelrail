package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestScheduledTaskAttention_RepeatedFailures(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	for id, failures := range map[string]int{"sct_bad": 3, "sct_ok": 2, "sct_off": 5} {
		if err := db.SaveScheduledTask(ctx, store.ScheduledTask{
			ID: id, ServiceName: "web", Command: []string{"secret-command"}, Schedule: "0 3 * * *", Enabled: id != "sct_off",
		}); err != nil {
			t.Fatal(err)
		}
		for range failures {
			if err := db.RecordScheduledTaskRun(ctx, id, time.Now(), "failed", "secret-output"); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.scheduledTaskAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].ID != "scheduled_task_failing:sct_bad" || items[0].Link != "/apps/web/scheduled-tasks" {
		t.Fatalf("items = %+v, want only sct_bad", items)
	}
	if got := items[0]; got.Params["can_run"] != "false" || got.Detail != "task sct_bad failed 3 runs in a row" {
		t.Fatalf("read only caller item = %+v", got)
	}
	if got := rt.scheduledTaskAttentionItems(r, nil); len(got) != 0 {
		t.Fatalf("no read ability = %d items", len(got))
	}
}
