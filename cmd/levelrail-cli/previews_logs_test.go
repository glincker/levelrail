package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsPreviewsLogsReadsThePreviewApp(t *testing.T) {
	var logPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/apps/web/previews" {
			_, _ = w.Write([]byte(`[{"app_name":"web","pr_number":7,"preview_app_id":"web-pr-7","status":"active"}]`))
			return
		}
		logPaths = append(logPaths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"stream\":\"stdout\",\"line\":\"live line\"}\n\n"))
			return
		}
		_, _ = w.Write([]byte(`{"entries":[{"stream":"stdout","message":"old"},{"stream":"stdout","message":"stored line"}],"total":2}`))
	}))
	defer srv.Close()
	env := func(k string) (string, bool) {
		if k == envLogFollowRetryWindow {
			return "0", true
		}
		return "", false
	}
	cli := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		full := append([]string{"apps", "previews", "logs"}, args...)
		code := run("levelrail-cli-test", append(full, "--api-url", srv.URL), &stdout, &stderr, env)
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := cli("web", "7", "--tail", "1")
	if code != exitOK || !strings.Contains(out, "stored line") || strings.Contains(out, "old") {
		t.Fatalf("stored: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	code, out, errOut = cli("web", "7", "--follow")
	if code != exitOK || !strings.Contains(out, "live line") {
		t.Fatalf("follow: code=%d stdout=%q stderr=%q paths=%v", code, out, errOut, logPaths)
	}
	for _, p := range logPaths {
		if !strings.HasPrefix(p, "/api/v1/apps/web-pr-7/") {
			t.Fatalf("read logs of the wrong app: %s", p)
		}
	}
	if code, _, _ = cli("web", "8"); code == exitOK {
		t.Fatal("an unknown pull request must fail")
	}
}
