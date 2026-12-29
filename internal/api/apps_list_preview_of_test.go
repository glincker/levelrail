package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestListAppsMarksPreviews(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, name := range []string{"shop", "shop-pr-7"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "a:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{ID: "pv1", AppName: "shop", PRNumber: 7, PreviewAppID: "shop-pr-7", Status: store.PreviewStatusActive}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/apps", nil)
	req.AddCookie(loginTestSession(t, rt, db))
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET apps = %d: %s", rec.Code, rec.Body.String())
	}
	var rows []struct {
		Name      string                `json:"name"`
		PreviewOf *appPreviewOfResource `json:"preview_of"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	got := map[string]*appPreviewOfResource{}
	for _, r := range rows {
		got[r.Name] = r.PreviewOf
	}
	if len(got) != 2 || got["shop"] != nil {
		t.Fatalf("rows = %v", got)
	}
	if p := got["shop-pr-7"]; p == nil || p.App != "shop" || p.PRNumber != 7 {
		t.Fatalf("preview_of = %+v, want shop #7", p)
	}
}

func TestPreviewOfNeedsReadableParent(t *testing.T) {
	parents := map[string]appPreviewOfResource{"shop-pr-7": {App: "shop", PRNumber: 7}}
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	if previewOf(parents, store.DesiredService{Name: "shop-pr-7"}, none) != nil {
		t.Error("an unreadable parent must not be named")
	}
	if previewOf(parents, store.DesiredService{Name: "shop-pr-7-web", AppID: "shop-pr-7"}, all) == nil {
		t.Error("a compose preview member must be marked")
	}
	if previewOf(parents, store.DesiredService{Name: "shop"}, all) != nil {
		t.Error("a plain app must not be marked")
	}
}
