package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/firstanswer"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppFirstAnswer(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.execRuntime = func(string) (docker.Runtime, error) { return &fakeExecAppRuntime{}, nil }
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("save: %v", err)
	}
	ask := func(name, query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+name+"/first-answer"+query, nil)
		req.SetPathValue("name", name)
		rec := httptest.NewRecorder()
		rt.handleGetAppFirstAnswer(rec, req)
		return rec
	}

	if got := ask("web", "?since=yesterday").Code; got != http.StatusBadRequest {
		t.Errorf("bad since: status %d", got)
	}
	if got := ask("ghost", "").Code; got != http.StatusNotFound {
		t.Errorf("unknown app: status %d", got)
	}
	rec := ask("web", "?since=2026-12-31T10:00:00Z")
	var res firstanswer.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode %d: %v", rec.Code, err)
	}
	if res.Status != firstanswer.NotChecked || res.Attempts != 1 || res.Path != "/" || res.Detail == "" {
		t.Errorf("no container: %+v", res)
	}
}
