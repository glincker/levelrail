package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestInventoryExport(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "=HYPERLINK(1)|x", Port: 3000,
		Env: map[string]string{"TOKEN": "hunter2-secret"},
	}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	cookie := loginTestSession(t, rt, db)

	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/inventory/export"+query, ""))
		return rec
	}

	for query, want := range map[string][]string{
		"":           {"app,web,'=HYPERLINK(1)|x,", "database,main,postgres:16,,,off"},
		"?format=md": {`| app | web | =HYPERLINK(1)\|x |`, "| database | main | postgres:16 |"},
	} {
		rec := get(query)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: status = %d body %s", query, rec.Code, rec.Body)
		}
		body := rec.Body.String()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%q: missing %q in %s", query, w, body)
			}
		}
		if strings.Contains(body, "hunter2-secret") || strings.Contains(body, "TOKEN") {
			t.Errorf("%q: env leaked: %s", query, body)
		}
	}
	if rec := get("?format=pdf"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad format status = %d", rec.Code)
	}
}
