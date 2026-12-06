package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSecretLeaksTenantScope(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "example/fake:1"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	saved, _, err := db.RecordSecretLeak(ctx, store.SecretLeak{App: "other", Kind: store.SecretLeakKindSecret, Name: "THEIR_KEY", Count: 1, FirstSeen: now, LastSeen: now}, time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, ""))
		return rec
	}
	if rec := do(http.MethodGet, "/api/v1/apps/web/secret-leaks"); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("web list = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/secret-leaks/"+saved.ID+"/dismiss"); rec.Code != http.StatusNotFound {
		t.Fatalf("cross app dismiss = %d", rec.Code)
	}
	rec := do(http.MethodGet, "/api/v1/apps/other/secret-leaks")
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0]["name"] != "THEIR_KEY" {
		t.Fatalf("other list = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, "/api/v1/apps/other/secret-leaks/"+saved.ID+"/dismiss"); rec.Code != http.StatusNoContent {
		t.Fatalf("dismiss = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodGet, "/api/v1/apps/other/secret-leaks"); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("after dismiss = %s", rec.Body)
	}
	if rec := do(http.MethodGet, "/api/v1/apps/missing/secret-leaks"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d", rec.Code)
	}
}
