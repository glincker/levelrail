package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestIaCUnmanagedListsOnlyUnowned(t *testing.T) {
	rt, db, cookie := stackFixture(t)
	if code, out := stackApply(t, rt, cookie, stackTestDocs("ghcr.io/acme/web:1.0.0"), nil); code != http.StatusOK {
		t.Fatalf("stack apply = %d %+v", code, out)
	}
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "loose", Image: "nginx", Port: 80}); err != nil {
		t.Fatal(err)
	}
	var out unmanagedResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/iac/unmanaged", ""), &out); code != http.StatusOK {
		t.Fatalf("unmanaged = %d", code)
	}
	if len(out.Apps) != 1 || out.Apps[0].Name != "loose" {
		t.Fatalf("apps = %+v", out.Apps)
	}
	if _, err := db.ExecContext(t.Context(), "DROP TABLE stack_resources"); err != nil {
		t.Fatal(err)
	}
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/iac/unmanaged", ""), nil); code != http.StatusInternalServerError {
		t.Fatalf("failed owner lookup = %d, want 500", code)
	}
}

func TestInstallTopologyFormats(t *testing.T) {
	rt, db, cookie := stackFixture(t)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "loose", Image: "nginx", Port: 80, Domains: []string{"a.example.com"}}); err != nil {
		t.Fatal(err)
	}
	for format, want := range map[string]string{"mermaid": "flowchart LR", "dot": "digraph topology"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/topology?format="+format, ""))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), want) || !strings.Contains(rec.Body.String(), "app: loose") {
			t.Fatalf("%s = %d %q", format, rec.Code, rec.Body.String())
		}
	}
}

func TestInstallTopologyAndUnmanagedFollowReadAccess(t *testing.T) {
	rt, tok, _ := newScopedListFixture(t)
	for _, path := range []string{"/api/v1/topology", "/api/v1/topology?format=dot", "/api/v1/iac/unmanaged"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, "alpha-app") || strings.Contains(body, "beta") {
			t.Fatalf("%s = %d %s", path, rec.Code, body)
		}
	}
}

func TestRenderTopologyEscapesHostileLabels(t *testing.T) {
	g := topologyGraph{Nodes: []topologyNode{{ID: "app:x", Kind: "app", Label: "a\"]\n click n0 \\\"<x>"}}}
	m := renderTopology(g, topologyFormatMermaid)
	if strings.Count(m, "\n") != 2 || strings.Count(m, `"`) != 2 || strings.Contains(m, "<x>") {
		t.Fatalf("mermaid = %q", m)
	}
	d := renderTopology(g, topologyFormatDOT)
	if strings.Count(d, "\n") != 4 || !strings.Contains(d, `a\"]  click n0 \\\"<x>"];`) {
		t.Fatalf("dot = %q", d)
	}
}
