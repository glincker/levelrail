package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func deleteWebApp(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodDelete, "/api/v1/apps/web", ""))
	if rec.Code >= http.StatusMultipleChoices {
		t.Fatalf("delete app: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestDeleteApp_RemovesItsPreviewsAndOnlyThose(t *testing.T) {
	rt, db, secret, _ := setUpPreviewAppWithDatabase(t)
	ctx := context.Background()
	openPR(t, rt, secret, 1)
	openPR(t, rt, secret, 2)
	if _, err := db.GetDesiredDatabase(ctx, "web-pr-1-db-main"); err != nil {
		t.Fatalf("preview database before delete: %v", err)
	}
	seedApp(t, db, "other-pr-1")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
		ID: "other-preview", AppName: "other", PRNumber: 1, PreviewAppID: "other-pr-1",
		Branch: "b", HeadSHA: "sha", Status: store.PreviewStatusActive, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	deleteWebApp(t, rt, db)

	if left := previewPRs(t, rt); len(left) != 0 {
		t.Fatalf("previews left = %v", left)
	}
	for _, name := range []string{"web-pr-1", "web-pr-2"} {
		if _, err := db.GetDesiredService(ctx, name); !errors.Is(err, store.ErrServiceNotFound) {
			t.Errorf("%s: error = %v, want it gone", name, err)
		}
		if _, err := db.GetDesiredDatabase(ctx, name+"-db-main"); !errors.Is(err, store.ErrDatabaseNotFound) {
			t.Errorf("%s database: error = %v, want it gone", name, err)
		}
	}
	if _, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "other", 1); err != nil {
		t.Errorf("another app's preview: %v", err)
	}
	if _, err := db.GetDesiredService(ctx, "other-pr-1"); err != nil {
		t.Errorf("another app's preview service: %v", err)
	}
}

func TestDeleteApp_FailedPreviewTeardownIsFinishedBySweep(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	openPR(t, rt, secret, 1)
	healthy := rt.appGroups
	rt.appGroups = appDeleteFails{healthy}

	deleteWebApp(t, rt, db)

	if got := previewPRs(t, rt); got[1] != store.PreviewStatusRemoving {
		t.Fatalf("previews = %v, want #1 kept as removing", got)
	}
	rt.appGroups = healthy
	if n := sweepCount(t, rt); n != 1 {
		t.Fatalf("swept = %d, want 1", n)
	}
	if left := previewPRs(t, rt); len(left) != 0 {
		t.Fatalf("previews left = %v", left)
	}
}
