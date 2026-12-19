package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleUpdateApp_RejectsInvalidImageReference(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps",
		`{"name":"web","image":"registry.example.com/team/web:1","port":80}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web", `{"image":"Bad Image:::"}`))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not a valid image reference") {
		t.Fatalf("invalid image on edit = %d %s", rec.Code, rec.Body.String())
	}
}
