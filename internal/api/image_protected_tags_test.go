package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestImageProtectedTags_Lifecycle(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	const base = "/api/v1/images/protected-tags"
	if rec := rsDo(t, rt, cookie, http.MethodPost, base, `{"pattern":"v1.*"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d: %s", rec.Code, rec.Body)
	}
	if rec := rsDo(t, rt, cookie, http.MethodPost, base, `{"pattern":"v1.*"}`); rec.Code != http.StatusOK {
		t.Fatalf("repeat add = %d", rec.Code)
	}
	if rec := rsDo(t, rt, cookie, http.MethodPost, base, `{"pattern":"a/b"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad pattern = %d", rec.Code)
	}
	rec := rsDo(t, rt, cookie, http.MethodGet, base, "")
	if rec.Code != http.StatusOK || strings.Count(rec.Body.String(), "v1.*") != 1 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if rec := rsDo(t, rt, cookie, http.MethodDelete, base+"?scope=global&pattern=v1.*", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec := rsDo(t, rt, cookie, http.MethodDelete, base+"?pattern=v1.*", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d", rec.Code)
	}
}
