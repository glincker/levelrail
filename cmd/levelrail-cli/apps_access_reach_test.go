package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const reachPlanFixture = `{"app":"web","preset":"local","before":[],"after":[],"allowed":[],"warnings":[],"ports":[],
"steps":[{"kind":"create_rule","rule":{"name":"one"}},{"kind":"create_rule","rule":{"name":"two"}},{"kind":"delete_rule","rule_id":"old"}],
"undo":{"preset":"addresses","addresses":["198.51.100.0/24"],"open_paths":["/hooks/*"],"sign_in":false}}`

func TestRun_AppsAccessPreset(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failOn    string
		wantCalls []string
	}{
		{"creates before it deletes", "", []string{"POST one", "POST two", "DELETE old"}},
		{"takes new rules back when one is refused", "two", []string{"POST one", "POST two", "DELETE new-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A saved login on the developer's machine must not reach the test server.
			for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
				t.Setenv(k, t.TempDir())
			}
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case http.MethodGet:
					_, _ = w.Write([]byte(reachPlanFixture))
				case http.MethodPost:
					raw, _ := io.ReadAll(r.Body)
					name := "one"
					if strings.Contains(string(raw), `"two"`) {
						name = "two"
					}
					calls = append(calls, "POST "+name)
					if name == tc.failOn {
						w.WriteHeader(http.StatusForbidden)
						_, _ = w.Write([]byte(`{"error":"no"}`))
						return
					}
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"id":"new-1","name":"one"}`))
				case http.MethodDelete:
					calls = append(calls, "DELETE "+r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer srv.Close()
			var out, errOut strings.Builder
			code := run("levelrail-cli", []string{"apps", "access", "web", "local", "--yes", "--api-url", srv.URL}, &out, &errOut, envMap())
			if (code == exitOK) != (tc.failOn == "") || !slices.Equal(calls, tc.wantCalls) {
				t.Fatalf("exit %d, calls = %v, want %v\n%s", code, calls, tc.wantCalls, errOut.String())
			}
			if tc.failOn == "" && !strings.Contains(out.String(), "apps access web only --address 198.51.100.0/24 --open-path '/hooks/*' --sign-in off") {
				t.Errorf("undo command missing: %s", out.String())
			}
		})
	}
}
