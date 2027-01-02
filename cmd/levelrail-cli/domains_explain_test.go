package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_DomainsExplain(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := new(strings.Builder)
		_, _ = io.Copy(body, r.Body)
		got = r.Method + " " + r.URL.Path + " " + body.String()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"steps":[{"stage":"forwarders","outcome":"proxied to app api as /x","final":true}],"warnings":["forwarder 2 never matches"]}`))
	}))
	t.Cleanup(srv.Close)
	out, _ := runCLIExpectOK(t, []string{"domains", "explain", "web", "a.example.com", "--path", "/x", "--method", "post", "--api-url", srv.URL})
	for _, want := range []string{"POST /api/v1/apps/web/domains/a.example.com/policies/preview", `"method":"POST"`, `"path":"/x"`} {
		if !strings.Contains(got, want) {
			t.Errorf("request = %s, want it to contain %s", got, want)
		}
	}
	for _, want := range []string{"forwarders: proxied to app api as /x", "warning: forwarder 2 never matches"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to contain %q", out, want)
		}
	}
}
