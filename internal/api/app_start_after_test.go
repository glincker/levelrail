package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppStartAfter(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	for _, tc := range []struct {
		name, app, body string
		want            int
	}{
		{"set", "web", `{"start_after":["app:api"]}`, http.StatusOK},
		{"cycle", "api", `{"start_after":["app:web"]}`, http.StatusConflict},
		{"unknown target", "web", `{"start_after":["database:nope"]}`, http.StatusBadRequest},
		{"bad ref", "web", `{"start_after":["nope"]}`, http.StatusBadRequest},
		{"unknown app", "gone", `{"start_after":[]}`, http.StatusNotFound},
		{"clear", "web", `{"start_after":[]}`, http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/"+tc.app+"/start-after", tc.body))
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d, body = %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}
}
