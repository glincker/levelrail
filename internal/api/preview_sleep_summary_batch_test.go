package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type previewBatchSleep struct {
	AppSleepStore
	gets, lists int
}

func (p *previewBatchSleep) GetAppSleep(ctx context.Context, name string) (store.AppSleep, error) {
	p.gets++
	return p.AppSleepStore.GetAppSleep(ctx, name)
}

func (p *previewBatchSleep) ListAppSleep(ctx context.Context) ([]store.AppSleep, error) {
	p.lists++
	return p.AppSleepStore.ListAppSleep(ctx)
}

func TestPreviewIdleReportReadsSleepOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedApp(t, db, "web")
	for i := 1; i <= 2; i++ {
		app := fmt.Sprintf("web-pr-%d", i)
		seedApp(t, db, app)
		if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
			ID: app, AppName: "web", PRNumber: i, PreviewAppID: app,
			Status: store.PreviewStatusActive, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetAppSleepIdle(ctx, "web-pr-1", 5, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "web-pr-1", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	sleep := &previewBatchSleep{AppSleepStore: rt.appSleep}
	rt.appSleep = sleep

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews/idle", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got previewIdleReport
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Previews) != 2 || got.Asleep != 1 {
		t.Fatalf("report = %+v", got)
	}
	for _, p := range got.Previews {
		if want := p.PRNumber == 1; p.Asleep != want || (p.IdleMinutes == 5) != want {
			t.Fatalf("preview %d = %+v", p.PRNumber, p)
		}
	}
	if sleep.gets != 0 || sleep.lists != 1 {
		t.Fatalf("gets = %d, lists = %d, want 0 and 1", sleep.gets, sleep.lists)
	}
}

func TestPreviewIdleReportReadsStatsOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedApp(t, db, "web")
	for i := 1; i <= 2; i++ {
		app := fmt.Sprintf("web-pr-%d", i)
		seedApp(t, db, app)
		if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
			ID: app, AppName: "web", PRNumber: i, PreviewAppID: app,
			Status: store.PreviewStatusActive, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}
	}
	sleep := &countingSleepStats{DB: db}
	rt.appSleep = sleep

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews/idle", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if sleep.batch != 1 || sleep.single != 0 {
		t.Fatalf("batch = %d, single = %d, want 1 and 0", sleep.batch, sleep.single)
	}
}
