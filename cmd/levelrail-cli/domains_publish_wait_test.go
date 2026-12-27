package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func publishWaitServer(checkResult string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/cloudflare-tunnel/check") {
			_, _ = io.WriteString(w, `{"hostname":"nas.example.com","result":"`+checkResult+`"}`)
			return
		}
		_, _ = io.WriteString(w, `{"app_id":"docs","hostname":"nas.example.com","service":"https://localhost:443","plan_hash":"h1","check_result":"pending","changes":[]}`)
	}))
}

func TestDomainsPublishWait(t *testing.T) {
	setTestHome(t, t.TempDir())
	srv := publishWaitServer("ok")
	defer srv.Close()
	args := []string{"domains", "publish", "nas.example.com", "--app", "docs", "--otp", "123456", "--wait", "--timeout", "1s", "--poll", "10ms", "--api-url"}
	out, _ := runCLIExpectOK(t, append(args, srv.URL))
	for _, want := range []string{"published: https://nas.example.com", "domains unpublish nas.example.com --app docs"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}

	down := publishWaitServer("no_route")
	defer down.Close()
	var stdout, stderr strings.Builder
	args[9] = "30ms"
	if code := run("levelrail-cli", append(args, down.URL), &stdout, &stderr, envMap()); code != exitNotLive {
		t.Fatalf("exit %d, want %d: %s", code, exitNotLive, stderr.String())
	}
}
