package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppsRequestsDispatch(t *testing.T) {
	t.Parallel()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	noEnv := func(string) (string, bool) { return "", false }
	for _, args := range [][]string{{"start", "web", "--for", "5m"}, {"stop", "web"}, {"list", "web"}, {"show", "web", "3"}, {"replay", "web", "3"}, {"start"}} {
		var out, errOut bytes.Buffer
		args = append(args, "--api-url", srv.URL, "--token", "t")
		if args[1] == "--api-url" {
			args = []string{"--api-url", srv.URL, "--token", "t", "start"}
		}
		if code := runAppsRequests("cli", args, &out, &errOut, noEnv); code != exitOK {
			t.Fatalf("%v = %d: %s", args, code, errOut.String())
		}
	}
	want := []string{
		"POST /api/v1/apps/web/request-capture", "DELETE /api/v1/apps/web/request-capture", "GET /api/v1/apps/web/request-capture",
		"GET /api/v1/apps/web/request-capture/requests/3", "POST /api/v1/apps/web/request-capture/requests/3/replay",
		// An app named like a verb still gets its traffic series.
		"GET /api/v1/apps/start/requests",
	}
	if len(got) != len(want) {
		t.Fatalf("calls = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call %d = %q, want %q", i, got[i], want[i])
		}
	}
}
