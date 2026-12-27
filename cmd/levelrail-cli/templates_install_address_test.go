package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_TemplatesInstallPrintsAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/install") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"app_id":"wiki","revision":1,"services":[{"name":"wiki-web","image":"wiki:2","port":3000,"domains":["wiki.example.com"]},{"name":"wiki-admin","image":"wiki:2","port":3001}]}`)
	}))
	defer srv.Close()
	out, _ := runCLIExpectOK(t, []string{"templates", "install", "wikijs", "--api-url", srv.URL})
	for _, want := range []string{"wiki-web: https://wiki.example.com", "domains add wiki-admin <domain>"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
