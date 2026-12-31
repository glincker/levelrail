package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseSchemaExport(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	// No columns, so the same canned reply also decodes as the foreign key list.
	cell := `[{"schema":"public","name":"users","kind":"table","columns":[],"indexes":[]}]`
	fake.out = "json_agg\n\"" + strings.ReplaceAll(cell, `"`, `""`) + "\"\n"

	for query, want := range map[string][2]string{
		"":                {"main-schema.md", "## public.users (table)"},
		"?format=mermaid": {"main-schema.mmd", "erDiagram"},
	} {
		rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/schema/export"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: status %d body %s", query, rec.Code, rec.Body.String())
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, want[0]) || !strings.Contains(rec.Body.String(), want[1]) {
			t.Errorf("%q: disposition %q body %s", query, cd, rec.Body.String())
		}
	}

	for path, want := range map[string]int{
		"main/schema/export?format=sql": http.StatusBadRequest,
		"ghost/schema/export":           http.StatusNotFound,
	} {
		if rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/"+path, ""); rec.Code != want {
			t.Errorf("%s: status %d, want %d", path, rec.Code, want)
		}
	}

	const plaintext = "read-only" //nolint:gosec // fake fixture
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_r", Name: "r", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, "/api/v1/databases/main/schema/export", "", plaintext))
	if rec.Code != http.StatusForbidden {
		t.Errorf("plain read token: status %d, want 403", rec.Code)
	}
}
