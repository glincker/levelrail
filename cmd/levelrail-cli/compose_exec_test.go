package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestComposeExecTargetsTheMemberApp(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"stdout":"ok","exit_code":0}`))
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runComposeExec("cli", []string{"shop", "web", "--api-url", srv.URL, "--token", "t", "--", "ls", "-la"}, &out, &errOut, env)
	if code != exitOK || path != "/api/v1/apps/shop-web/exec" || out.String() != "ok" {
		t.Fatalf("code %d path %q out %q err %q", code, path, out.String(), errOut.String())
	}
}
