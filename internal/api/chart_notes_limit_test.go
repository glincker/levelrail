package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestChartNotesCapAndTimeRange(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedV2Apps(t, db)
	t.Setenv("APP_CHART_NOTES_MAX_PER_APP", "1")
	t.Setenv("APP_CHART_NOTE_MAX_OFFSET_DAYS", "2")

	post := func(app, body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/chart-notes", body))
		return rec.Code
	}
	for _, at := range []time.Time{time.Now().AddDate(0, 0, 3), time.Now().AddDate(0, 0, -3)} {
		if code := post("web", `{"text":"far","at":"`+at.UTC().Format(time.RFC3339)+`"}`); code != http.StatusBadRequest {
			t.Errorf("at %s: %d, want 400", at, code)
		}
	}
	if code := post("web", `{"text":"one"}`); code != http.StatusCreated {
		t.Fatalf("first: %d", code)
	}
	if code := post("web", `{"text":"two"}`); code != http.StatusConflict {
		t.Fatalf("over cap: %d, want 409", code)
	}
	if code := post("worker", `{"text":"other app"}`); code != http.StatusCreated {
		t.Fatalf("cap must be per app: %d", code)
	}
}
