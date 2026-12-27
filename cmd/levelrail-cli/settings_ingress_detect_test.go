package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsIngressDetectAppsDomain(t *testing.T) {
	cases := []struct{ name, answer, want string }{
		{"wildcard points here", "203.0.113.5", "--apps-base-domain apps.example.com"},
		{"points elsewhere", "198.51.100.1", "add a DNS A record *.apps.example.com"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/settings/ingress":
					_, _ = io.WriteString(w, `{"primary_domain":"hub.example.com","public_host":"203.0.113.5"}`)
				case "/api/v1/dns/check":
					_, _ = io.WriteString(w, `{"answers":[{"server":"1.1.1.1:53","source":"resolver","values":["`+c.answer+`"]}]}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			out, _ := runCLIExpectOK(t, []string{"settings", "ingress", "get", "--detect-apps-domain", "--api-url", srv.URL})
			if !strings.Contains(out, c.want) {
				t.Fatalf("output lacks %q:\n%s", c.want, out)
			}
		})
	}
}
