package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsReadViews(t *testing.T) {
	cases := []struct{ verb, path string }{
		{"alert-history", "/api/v1/apps/web/alert-history"},
		{"buckets", "/api/v1/apps/web/buckets"},
		{"badge", "/api/v1/apps/web/badge"},
	}
	for _, tc := range cases {
		t.Run(tc.verb, func(t *testing.T) {
			var gotMethod, gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"marker":"seen"}`))
			}))
			defer srv.Close()

			stdout, _ := runCLIExpectOK(t, []string{"apps", tc.verb, "web", "--api-url", srv.URL})

			if gotMethod != http.MethodGet || gotPath != tc.path {
				t.Errorf("request = %s %s, want GET %s", gotMethod, gotPath, tc.path)
			}
			if !strings.Contains(stdout, "seen") {
				t.Errorf("stdout = %q, want the response body", stdout)
			}
		})
	}
}
