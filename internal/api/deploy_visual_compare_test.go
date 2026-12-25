package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/preview"
	"github.com/glincker/levelrail/internal/store"
)

func TestDeployVisualCompare(t *testing.T) {
	rt, db, fp := newPreviewTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedScheduledTaskApp(t, db, "other")
	base := time.Now().UTC().Truncate(time.Millisecond)
	attempt := func(app, id string, minute int) {
		t.Helper()
		if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
			ID: id, ServiceName: app, Image: app + ":" + id, Source: store.DeployAttemptSourceManual,
			Status: store.DeployAttemptStatusSucceeded, StartedAt: base.Add(time.Duration(minute) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	picture := func(app, id string, block image.Rectangle) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, 320, 200))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(img, block, image.NewUniform(color.Black), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
		fp.addOK(t, app, id)
		if err := os.WriteFile(filepath.Join(fp.dir, id+".jpg"), buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	header := image.Rect(0, 0, 320, 32)
	attempt("web", "dep_1", 0)
	attempt("web", "dep_nopic", 1)
	attempt("web", "dep_card", 2)
	attempt("web", "dep_2", 3)
	attempt("other", "dep_other", 0)
	picture("web", "dep_1", header)
	picture("web", "dep_2", header.Union(image.Rect(0, 0, 320, 96)))
	picture("web", "dep_card", header)
	picture("other", "dep_other", header)
	site := fp.records["dep_card"]
	site.Source = preview.SourceOGImage
	fp.records["dep_card"] = site
	fp.records["dep_nopic"] = preview.Record{DeploymentID: "dep_nopic", App: "web", Path: "/", Status: preview.StatusSkipped, Reason: preview.ReasonAuthWall}

	get := func(query string) (int, deployVisualCompareResource) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/visual-compare"+query, ""))
		var out deployVisualCompareResource
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, out
	}

	// Without "to" the newest successful deploy is the other side.
	code, got := get("?from=dep_1")
	if code != http.StatusOK || got.State != visualCompareOK || got.To.DeployID != "dep_2" || !got.Changed || len(got.Areas) != 1 {
		t.Fatalf("changed page: code %d, %+v", code, got)
	}
	if got.ChangedPercent < 30 || got.ChangedPercent > 34 || got.From.ImageURL == "" || got.To.ImageURL == "" {
		t.Errorf("changed page: %+v", got)
	}
	if _, got = get("?from=dep_1&to=dep_1"); got.State != visualCompareOK || got.Changed || len(got.Areas) != 0 {
		t.Errorf("same picture: %+v", got)
	}
	if _, got = get("?from=dep_nopic&to=dep_2"); got.State != visualCompareNoPicture || got.From.Reason != preview.ReasonAuthWall || got.From.ImageURL != "" {
		t.Errorf("missing picture: %+v", got)
	}
	if _, got = get("?from=dep_card&to=dep_2"); got.State != visualCompareNotComparable || got.Changed {
		t.Errorf("site image against screenshot: %+v", got)
	}
	if code, _ = get("?from=dep_other&to=dep_2"); code != http.StatusNotFound {
		t.Errorf("another app's deploy: code %d, want 404", code)
	}
	if code, _ = get(""); code != http.StatusBadRequest {
		t.Errorf("no from: code %d, want 400", code)
	}
}
