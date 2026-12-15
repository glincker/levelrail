package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

type consoleHubFake struct{ CloudflareHubService }

func (consoleHubFake) TokenFor(context.Context, string) (string, error) { return "tok-console", nil }

func TestCloudflareConsoleZonesAndDryRun(t *testing.T) {
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active","plan":{"name":"Free"},"name_servers":["a.ns"]}],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/settings":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"ssl","value":"full"}]}`)
		default:
			writes.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/zones", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ssl":"full"`) || strings.Contains(rec.Body.String(), "tok-console") {
		t.Fatalf("list %d: %s", rec.Code, rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPatch, "/api/v1/cloudflare/zones/example.com/settings?dry_run=true", `{"ssl":"strict"}`)
	var out cloudflarehub.Outcome
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || !out.DryRun || len(out.Plan.Diff) != 1 || writes.Load() != 0 {
		t.Fatalf("dry run %d: %s writes=%d", rec.Code, rec.Body, writes.Load())
	}

	rec = doPolicy(t, rt, cookie, http.MethodPatch, "/api/v1/cloudflare/zones/example.com/settings", `{"ssl":"bogus"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad enum %d: %s", rec.Code, rec.Body)
	}
}
