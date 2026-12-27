package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// partialServer fails one path; sources it does not fake answer 404.
func partialServer(t *testing.T, path string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, path) {
			w.WriteHeader(status)
			return
		}
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/apps"), strings.HasSuffix(p, "/certificates"):
			_, _ = io.WriteString(w, `[]`)
		case strings.HasSuffix(p, "/doctor"), strings.HasSuffix(p, "/feed"), strings.HasSuffix(p, "/whoami"):
			_, _ = io.WriteString(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAttentionPartialReadIsNeverHealthy(t *testing.T) {
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tc := range []struct {
		status int
		wantOK bool
	}{{http.StatusForbidden, true}, {http.StatusNotFound, true}, {http.StatusInternalServerError, false}} {
		srv := partialServer(t, "/nodes", tc.status)
		env := map[string]string{"APP_API_URL": srv.URL, "APP_API_TOKEN": "t"}
		lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
		for _, args := range [][]string{nil, {"--json"}} {
			var out, errOut strings.Builder
			code := runAttention("levelrail-cli", args, &out, &errOut, lookup)
			if (code == exitOK) != tc.wantOK {
				t.Errorf("%d %v: exit %d, stderr %q", tc.status, args, code, errOut.String())
			}
			if strings.Contains(out.String(), "healthy") || !strings.Contains(errOut.String(), "Could not check: list nodes") {
				t.Errorf("%d %v: stdout %q stderr %q", tc.status, args, out.String(), errOut.String())
			}
			var list []attentionItem
			if args != nil && json.Unmarshal([]byte(out.String()), &list) != nil {
				t.Errorf("%d: not a JSON array: %q", tc.status, out.String())
			}
		}
	}
}

func TestHomePartialReadIsNeverHealthy(t *testing.T) {
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := partialServer(t, "/nodes", http.StatusInternalServerError)
	env := map[string]string{"APP_API_URL": srv.URL, "APP_API_TOKEN": "t"}
	var out, errOut strings.Builder
	code := runHome("levelrail-cli", &out, &errOut, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if code != exitOK || strings.Contains(out.String(), "healthy") || !strings.Contains(out.String(), "Could not check: list nodes") {
		t.Fatalf("%d %q", code, out.String())
	}
}
