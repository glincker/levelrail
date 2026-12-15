package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestOfficeHours_StopThenStartThroughSweep(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web")
	inc, err := db.EnsureServiceIncarnation(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	past := now.Add(-time.Minute).Format(time.RFC3339)
	seed := func(action string) {
		t.Helper()
		row := store.AppRestartSchedule{AppName: "web", Action: action, Schedule: "0 3 * * *", Timezone: "UTC", Incarnation: inc, SetAt: past, NextRunAt: past}
		if err := db.SetAppRestartSchedule(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	seed(store.AppScheduleActionStop)
	if n, err := rt.SweepAppRestartSchedules(ctx, now); err != nil || n != 1 {
		t.Fatalf("stop sweep = %d, %v; want 1", n, err)
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); !svc.Suspended {
		t.Fatal("app is still running after the stop run")
	}
	seed(store.AppScheduleActionStart)
	if n, err := rt.SweepAppRestartSchedules(ctx, now); err != nil || n != 1 {
		t.Fatalf("start sweep = %d, %v; want 1", n, err)
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); svc.Suspended {
		t.Fatal("app is still stopped after the start run")
	}
}

func TestAppLinks_AddListRemoveAndRejectNonHTTPS(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		return doJSON(t, rt, method, path, body, cookie)
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/links", `{"label":"Runbook","url":"http://example.com/r"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("http url = %d, want 400", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/links", `{"label":"Runbook","url":"https://user:pw@example.com/r"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("credentials url = %d, want 400", rec.Code)
	}
	rec := do(http.MethodPost, "/api/v1/apps/web/links", `{"label":"Runbook","url":"https://example.com/runbook"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "https://example.com/runbook") {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	links, err := db.ListAppLinks(context.Background(), "web")
	if err != nil || len(links) != 1 {
		t.Fatalf("links = %v, %v", links, err)
	}
	if rec := do(http.MethodDelete, "/api/v1/apps/web/links/"+strconv.FormatInt(links[0].ID, 10), ""); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/apps/ghost/links", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d, want 404", rec.Code)
	}
}
