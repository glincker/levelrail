package ingress

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func TestRequestStatsDoesNotRecordHookSecrets(t *testing.T) {
	const key = "redact.example.test"
	req := httptest.NewRequest(http.MethodGet, "http://"+key+"/api/v1/hooks/calendar/s3cret.ics", nil)
	next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)
		return nil
	})
	if err := (requestStatsModule{Key: key}).ServeHTTP(httptest.NewRecorder(), req, next); err != nil {
		t.Fatal(err)
	}
	recs := DefaultAccessLog().Since([]string{key}, time.Time{})
	if len(recs) == 0 {
		t.Fatal("nothing recorded")
	}
	for _, rec := range recs {
		if strings.Contains(rec.Path, "s3cret") {
			t.Errorf("recorded path keeps the token: %s", rec.Path)
		}
	}
}
