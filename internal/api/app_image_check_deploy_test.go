package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/store"
)

func TestImageCheckOnDeploy(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		registry int
		status   int
		body     string
		stored   string
	}{
		{"missing tag", http.StatusNotFound, http.StatusUnprocessableEntity, "image_not_found", "/team/web:1"},
		{"found", http.StatusOK, http.StatusAccepted, `"deploy_id"`, "/team/web:2"},
		{"network error", 0, http.StatusAccepted, `"warning"`, "/team/web:2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
				w.WriteHeader(tt.registry)
			}))
			defer srv.Close()
			host, client := strings.TrimPrefix(srv.URL, "https://"), srv.Client()
			if tt.registry == 0 {
				srv.Close()
			}
			rt, db := newTestRouter(t)
			WithImageCheck(imageupdate.HTTPTagLister{Client: client})(rt)
			cookie := loginTestSession(t, rt, db)
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: host + "/team/web:1", Port: 3000}); err != nil {
				t.Fatalf("seed: %v", err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"`+host+`/team/web:2"}`))
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.body) {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if tt.registry == http.StatusOK && strings.Contains(rec.Body.String(), `"warning"`) {
				t.Fatalf("unexpected warning: %s", rec.Body.String())
			}
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil || svc.Image != host+tt.stored {
				t.Fatalf("stored = %+v, %v", svc, err)
			}
		})
	}
}
