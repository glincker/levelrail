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

func TestRemoveSitesOfEmptyApp_MarksSitePreviewsForSweep(t *testing.T) {
	rt, db, _, _, _, _ := setUpStaticPreviewApp(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := db.SaveApp(ctx, store.App{ID: "stack", Name: "stack", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", RootDir: t.TempDir(), Owner: "stack"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
		ID: "docs-preview", AppName: "docs", PRNumber: 3, PreviewAppID: "docs-pr-3",
		Branch: "b", HeadSHA: "sha", Status: store.PreviewStatusActive, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	rt.removeSitesOfEmptyApp(ctx, "stack")

	got, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "docs", 3)
	if err != nil || got.Status != store.PreviewStatusRemoving {
		t.Fatalf("preview = %+v, %v, want it marked removing", got, err)
	}
	if n := sweepCount(t, rt); n != 1 {
		t.Fatalf("swept = %d, want 1", n)
	}
}

func TestDeleteStaticSite_RemovesItsPreviews(t *testing.T) {
	rt, db, secret, _, _, _ := setUpStaticPreviewApp(t)
	ctx := context.Background()
	if rec := openPR(t, rt, secret, 42); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodDelete, "/api/v1/static-sites/web", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete site = %d %s", rec.Code, rec.Body.String())
	}

	if left := previewPRs(t, rt); len(left) != 0 {
		t.Fatalf("previews left = %v", left)
	}
	if _, err := db.GetStaticSite(ctx, "web-pr-42"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("preview site: error = %v, want it gone", err)
	}
}
