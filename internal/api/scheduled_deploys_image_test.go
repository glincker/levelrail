package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/imageupdate"
)

func TestScheduledDeployChecksImageAtSave(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, body string
		err        error
		status     int
	}{
		{"missing", "image_not_found", imageupdate.ErrImageNotFound, http.StatusUnprocessableEntity},
		{"unverified", "could not be verified", errors.New("no such host"), http.StatusCreated},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			WithImageCheck(fakeManifests{tt.err})(rt)
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/scheduled-deploys", `{"run_at":"`+at+`","image":"acme/web:2"}`))
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.body) {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}
