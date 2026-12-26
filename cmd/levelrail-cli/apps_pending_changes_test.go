package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsPendingChanges(t *testing.T) {
	cases := []struct {
		name, body string
		want       []string
	}{
		{name: "none", body: `{"apps":[]}`, want: []string{"no app has pending changes"}},
		{
			name: "waiting",
			body: `{"apps":[{"name":"web","changes":[{"kind":"env","keys":["A"]}],"skip_reason":"deploys are frozen: x"}]}`,
			want: []string{"web: env A", "skips it: deploys are frozen: x", "apps apply --all"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/pending-changes" {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", []string{"apps", "pending-changes", "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if code != exitOK {
				t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout = %q, want %q", stdout.String(), want)
				}
			}
		})
	}
}
