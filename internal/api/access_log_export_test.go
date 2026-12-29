package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
)

func TestEncodeAccessExport_EscapesFormulaCells(t *testing.T) {
	body, err := encodeAccessExport(logExportCSV, []accessSearchRow{{AccessRecord: ingress.AccessRecord{Host: "=cmd()", Path: "/a", Status: 200}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "'=cmd()") {
		t.Fatalf("csv = %q, want the formula cell escaped", body)
	}
}

func TestAccessSearchExport_SameVisibilityAsSearch(t *testing.T) {
	rt, tok, _ := newAccessSearchFixture(t)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		bearer(tok)(req)
		rt.Handler().ServeHTTP(w, req)
		return w
	}
	for _, format := range []string{"csv", "ndjson"} {
		w := get("/api/v1/logs/access?format=" + format)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "."+format) {
			t.Fatalf("%s: status %d headers %v", format, w.Code, w.Header())
		}
		if !strings.Contains(body, "alpha.example.com") || strings.Contains(body, "beta.example.com") {
			t.Fatalf("%s export leaked or missed rows: %s", format, body)
		}
	}
	if w := get("/api/v1/logs/access?format=xml"); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown format status %d, want 400", w.Code)
	}
}
