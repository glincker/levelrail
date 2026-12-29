package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAssignAdoptProject(t *testing.T) {
	rt, db, cookie := stackFixture(t)
	adoptRequest := func() *http.Request {
		return authedRequest(t, cookie, http.MethodPost, "/api/v1/stacks/shop-prod/plan", "")
	}
	app := "kind: App\nmetadata:\n  name: web\nspec:\n  service: {}\n"
	for _, tt := range []struct {
		project   string
		wantFiles int
	}{{"shop", 1}, {"brand-new", 2}} {
		req := stackRequest{Adopt: true, Project: tt.project, Files: []iacFile{{Name: "web.yaml", Content: app}}}
		rt.assignAdoptProject(adoptRequest(), &req)
		if len(req.Files) != tt.wantFiles || !strings.Contains(req.Files[0].Content, "project: "+tt.project) {
			t.Errorf("%s: files = %+v", tt.project, req.Files)
		}
	}
	plain := stackRequest{Project: "shop", Files: []iacFile{{Name: "web.yaml", Content: app}}}
	rt.assignAdoptProject(adoptRequest(), &plain)
	if plain.Files[0].Content != app {
		t.Error("a request without adopt was rewritten")
	}

	if err := db.SaveProject(t.Context(), store.Project{ID: "p-other", Name: "other", CreatedAt: "2026-10-25T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(t.Context(), "web", "p-other"); err != nil {
		t.Fatal(err)
	}
	taken := stackRequest{Adopt: true, Project: "shop", Files: []iacFile{{Name: "web.yaml", Content: app}}}
	rt.assignAdoptProject(adoptRequest(), &taken)
	if taken.Files[0].Content != app || len(taken.adoptNotes) != 1 || !strings.Contains(taken.adoptNotes[0], `"other"`) {
		t.Errorf("app of another project: files = %+v, notes = %v", taken.Files, taken.adoptNotes)
	}
}
