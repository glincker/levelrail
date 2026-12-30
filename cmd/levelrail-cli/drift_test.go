package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDrift(t *testing.T) {
	var fixed string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			fixed = r.URL.Path
			w.WriteHeader(http.StatusAccepted)
			return
		}
		_, _ = w.Write([]byte(`{"findings":[{"id":"abc","kind":"app","resource":"web","explanation":"differs","fix":{"method":"POST","path":"/api/v1/apps/web/apply-pending"}}]}`))
	}))
	defer srv.Close()
	env := func(string) (string, bool) { return "", false }
	flags := []string{"--api-url", srv.URL, "--token", "t"}

	var out, errOut bytes.Buffer
	if code := runDrift("cli", flags, &out, &errOut, env); code != exitDrift || !strings.Contains(out.String(), "abc") {
		t.Fatalf("list: code %d, out %q, err %q", code, out.String(), errOut.String())
	}
	if code := runDrift("cli", append([]string{"fix", "abc"}, flags...), &out, &errOut, env); code != exitOK {
		t.Fatalf("fix: code %d, err %q", code, errOut.String())
	}
	if fixed != "/api/v1/apps/web/apply-pending" {
		t.Fatalf("fix posted to %q", fixed)
	}
	if code := runDrift("cli", append([]string{"fix", "gone"}, flags...), &out, &errOut, env); code == exitOK {
		t.Fatal("an unknown id must fail")
	}
}
