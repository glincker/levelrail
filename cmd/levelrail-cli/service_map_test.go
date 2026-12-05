package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServiceMapCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/service-map" || r.URL.Query().Get("window") != "6h" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"window_seconds":21600,"span_limit":5,"truncated":true,"edges":[{"from":"web","to":"api","calls":4,"errors":1,"error_share":0.25,"p95_ms":12,"state":"errors"}]}`))
	}))
	defer srv.Close()
	out, _ := runCLIExpectOK(t, []string{"service-map", "--window", "6h", "--api-url", srv.URL, "--token", "t"})
	for _, want := range []string{"truncated", "web", "api", "25.0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
}
