package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsAutoHostWait(t *testing.T) {
	setTestHome(t, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/apps/web/auto-host":
			_, _ = w.Write([]byte(`{"enabled":true,"hostname":"web.203-0-113-5.sslip.io"}`))
		case "/api/v1/apps/web/urls":
			_, _ = w.Write([]byte(`{"app":"web","addresses":[{"kind":"domain","url":"https://web.203-0-113-5.sslip.io","via":"auto_dns"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	prev := addressAnswers
	t.Cleanup(func() { addressAnswers = prev })

	addressAnswers = func(context.Context, string) bool { return true }
	out, _ := runCLIExpectOK(t, []string{"apps", "auto-host", "web", "--wait", "--timeout", "1s", "--poll", "10ms", "--api-url", srv.URL})
	for _, want := range []string{"temporary address: https://web.203-0-113-5.sslip.io, answering", "--off"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}

	addressAnswers = func(context.Context, string) bool { return false }
	var stdout, stderr strings.Builder
	code := run("levelrail-cli", []string{"apps", "auto-host", "web", "--wait", "--timeout", "30ms", "--poll", "10ms", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code != exitNotLive {
		t.Fatalf("exit %d, want %d: %s", code, exitNotLive, stderr.String())
	}
}
