package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestRun_AppsHealth_DiscoverAll(t *testing.T) {
	var mu sync.Mutex
	gets := map[string]int{}
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		app := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/apps/"), "/")[0]
		switch {
		case r.URL.Path == "/api/v1/fleet-audit":
			_, _ = w.Write([]byte(`{"no_health_check":["web","quiet","raced","late"]}`))
		case strings.HasSuffix(r.URL.Path, "/health/discover"):
			ok := app != "quiet"
			_ = json.NewEncoder(w).Encode(healthDiscoveryResponse{Name: app, Attempts: []healthDiscoveryAttempt{{Path: "/healthz"}, {Path: "/health", Success: ok}}})
		case r.Method == http.MethodPut:
			if r.Header.Get("If-Match") != `"rev-`+app+`"` {
				t.Errorf("%s: If-Match = %q", app, r.Header.Get("If-Match"))
			}
			// "late" changes after the CLI's last read, so only the server can see it.
			if app == "late" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"health config changed","code":"health_changed"}`))
				return
			}
			var h serviceHealth
			_ = json.NewDecoder(r.Body).Decode(&h)
			puts = append(puts, app+" "+h.Readiness.Path)
			_ = json.NewEncoder(w).Encode(appHealthResource{Name: app, Health: &h})
		default:
			gets[app]++
			res := appHealthResource{Name: app, Revision: "rev-" + app}
			// "raced" gets a check from someone else between the plan and the write.
			if app == "raced" && gets[app] > 1 {
				res.Health = &serviceHealth{Readiness: &serviceProbe{Path: "/theirs"}}
			}
			_ = json.NewEncoder(w).Encode(res)
		}
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		args     []string
		wantPuts string
		want     []string
	}{
		{nil, "", []string{"planned", "no path", "nothing changed"}},
		{[]string{"--apply"}, "web /health", []string{"applied", "raced  no check  /health        skipped  health config changed since the plan", "late   no check  /health        skipped  health config changed since the plan"}},
	} {
		puts, gets = nil, map[string]int{}
		var stdout, stderr bytes.Buffer
		args := append([]string{"apps", "health", "discover", "--all", "--api-url", srv.URL, "--token", "t"}, tc.args...)
		if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitOK {
			t.Fatalf("%v: exit %d, stderr %s", tc.args, code, stderr.String())
		}
		if got := strings.Join(puts, ","); got != tc.wantPuts {
			t.Errorf("%v: puts = %q, want %q", tc.args, got, tc.wantPuts)
		}
		for _, s := range tc.want {
			if !strings.Contains(stdout.String(), s) {
				t.Errorf("%v: output missing %q:\n%s", tc.args, s, stdout.String())
			}
		}
	}
}
