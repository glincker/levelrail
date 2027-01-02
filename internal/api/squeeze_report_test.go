package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSqueezeAppsReadableLocalAndUnknownActivity(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, s := range []store.DesiredService{
		{Name: "web", Image: "nginx:1", Port: 80, Domains: []string{"web.example.com"}},
		{Name: "hidden", Image: "nginx:1", Port: 80},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetAppSleepIdle(ctx, "web", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := rt.squeezeApps(ctx, func(name string) bool { return name != "hidden" }, time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "web" || !got[0].OptedIn || !got[0].WakeOnRequest {
		t.Fatalf("apps = %+v, want only the readable web app, opted in and wakeable", got)
	}
	if !got[0].LastActivity.IsZero() || !got[0].SampledAt.IsZero() {
		t.Errorf("unmeasured app = %+v, want unknown activity and memory", got[0])
	}
}
