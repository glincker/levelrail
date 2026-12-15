package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/startorder"
)

func TestStartOrderStages(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "api")
	seedApp(t, db, "worker")
	if err := db.SetStartAfter(t.Context(), "api", []startorder.Ref{startorder.Database("pg")}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetStartAfter(t.Context(), "worker", []startorder.Ref{startorder.App("api")}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/start-order", ""))
	var got startOrderResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	if len(got.Stages) != 3 || got.Stages[0][0] != "database:pg" || got.Stages[1][0] != "app:api" || got.Stages[2][0] != "app:worker" {
		t.Fatalf("stages = %v, want pg, api, worker", got.Stages)
	}
}
