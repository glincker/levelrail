package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsRuntimesFix(t *testing.T) {
	t.Parallel()
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			_, _ = w.Write([]byte(`{"pull_request":{"number":7,"url":"https://example.test/pr/7"},"branch":"b"}`))
			return
		}
		_, _ = w.Write([]byte(`{"app":"web","status":"expired","change":{"product":"node","from":"16","to":"22","digest":"d","files":[],"kept":[],"images":[]}}`))
	}))
	defer srv.Close()
	run := func(extra ...string) string {
		var out, errOut bytes.Buffer
		args := append([]string{"fix", "web", "--api-url", srv.URL, "--token", "t"}, extra...)
		if code := runAppsRuntimes("cli", args, &out, &errOut, func(string) (string, bool) { return "", false }); code != exitOK {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		return out.String()
	}
	for _, args := range [][]string{nil, {"--dry-run", "--yes"}} {
		if out := run(args...); posts != 0 || !strings.Contains(out, "node 16 to 22") {
			t.Fatalf("%v wrote or showed nothing: %d %s", args, posts, out)
		}
	}
	if out := run("--yes"); posts != 1 || !strings.Contains(out, "#7") {
		t.Fatalf("open: %d %s", posts, out)
	}
}
