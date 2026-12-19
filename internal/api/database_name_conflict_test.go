package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A hidden database must not be told apart from a visible one by status, and its name collision
// must not confirm that it exists.
func TestDatabaseCreate_HiddenNameConflictIsGeneric(t *testing.T) {
	rt, _, cookie := scopedBulkFixture(t)
	create := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases", `{"name":"`+name+`","engine":"postgres","version":"16"}`))
		return rec
	}
	visible, hidden := create("open-db"), create("hidden-db")
	if visible.Code != http.StatusConflict || hidden.Code != http.StatusConflict {
		t.Fatalf("status visible=%d hidden=%d, want both 409; bodies %s / %s", visible.Code, hidden.Code, visible.Body.String(), hidden.Body.String())
	}
	if !strings.Contains(visible.Body.String(), "already exists") {
		t.Errorf("visible collision lost its helpful message: %s", visible.Body.String())
	}
	if strings.Contains(hidden.Body.String(), "exists") || !strings.Contains(hidden.Body.String(), msgNameUnavailable) {
		t.Errorf("hidden collision body = %s, want the generic message", hidden.Body.String())
	}
}
