package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedSleepingApp(t *testing.T, db *store.DB, name string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleepIdle(ctx, name, 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, name, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceSuspended(ctx, name, true); err != nil {
		t.Fatal(err)
	}
}

func assertNotSleeping(t *testing.T, db *store.DB, name string) {
	t.Helper()
	a, err := db.GetAppSleep(context.Background(), name)
	if err != nil || a.Sleeping {
		t.Fatalf("sleep = %+v %v, want mark cleared", a, err)
	}
}

func TestSleepEndedByBulkStop(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedSleepingApp(t, db, "web")
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	if status, msg := rt.runBulkAction(ctx, req, bulkAppsRequest{Action: bulkActionStop}, *svc); status != bulkStatusOK {
		t.Fatalf("stop = %s %s", status, msg)
	}
	assertNotSleeping(t, db, "web")
}
