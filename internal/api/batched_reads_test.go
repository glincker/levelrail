package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type countingApps struct {
	AppStore
	gets, lists int
}

func (c *countingApps) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	c.gets++
	return c.AppStore.GetDesiredService(ctx, name)
}

func (c *countingApps) ListDesiredServices(ctx context.Context) ([]store.DesiredService, error) {
	c.lists++
	return c.AppStore.ListDesiredServices(ctx)
}

func TestMultiAppReadsListOnce(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	apps := &countingApps{AppStore: rt.apps}
	rt.apps = apps

	loads := rt.pauseLoads(ctx, costBudgetView{now: time.Now()}, []string{"web", "api", "gone"})
	if len(loads) != 3 || loads[0].Replicas != 1 || loads[1].Replicas != 1 || loads[2].Replicas != 0 {
		t.Fatalf("loads = %+v", loads)
	}
	running := rt.appsRunning(ctx, []string{"web", "api"})
	if len(running) != 2 {
		t.Fatalf("running = %v", running)
	}
	if apps.gets != 0 || apps.lists != 2 {
		t.Fatalf("gets = %d, lists = %d, want 0 and 2", apps.gets, apps.lists)
	}
}

func TestPreviewStateReadsSleepOnce(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	if err := db.SetAppSleepIdle(ctx, "api", 5, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "api", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	sleep := &previewBatchSleep{AppSleepStore: rt.appSleep}
	rt.appSleep = sleep
	if !rt.anyAsleep(ctx, []store.DesiredService{{Name: "web"}, {Name: "api"}}) {
		t.Fatal("anyAsleep = false, want true")
	}
	if sleep.gets != 0 || sleep.lists != 1 {
		t.Fatalf("gets = %d, lists = %d, want 0 and 1", sleep.gets, sleep.lists)
	}
}
