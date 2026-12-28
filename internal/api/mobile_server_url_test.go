package api

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"
)

func TestMobileServerURLPrefersHTTPS(t *testing.T) {
	t.Setenv(envDashboardURL, "")
	tests := []struct {
		name, public, host, want string
		https                    bool
	}{
		{name: "https browser beats an http ip", public: "http://203.0.113.5:18080", host: "panel.example.com", https: true, want: "https://panel.example.com"},
		{name: "configured address over plain http", public: "http://203.0.113.5:18080", host: "203.0.113.5:18080", want: "http://203.0.113.5:18080"},
		{name: "nothing configured", host: "203.0.113.5:18080", want: "http://203.0.113.5:18080"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := &Router{publicDashboardURL: tc.public}
			r := httptest.NewRequest("GET", "/", nil)
			r.Host = tc.host
			if tc.https {
				r.TLS = &tls.ConnectionState{}
			}
			if got := rt.mobileServerURL(r); got != tc.want {
				t.Fatalf("mobileServerURL = %q, want %q", got, tc.want)
			}
		})
	}
}
