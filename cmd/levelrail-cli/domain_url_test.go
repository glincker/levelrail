package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDomainURL(t *testing.T) {
	tests := []struct {
		name string
		in   apiclient.IngressSettingsResource
		want string
	}{
		{"unknown ports", apiclient.IngressSettingsResource{}, "https://a.example.com"},
		{"public port wins", apiclient.IngressSettingsResource{PublicHTTPSPort: 8443, IngressHTTPSPort: 9443}, "https://a.example.com:8443"},
		{"upstream tls hides listen port", apiclient.IngressSettingsResource{TLSTerminatedUpstream: true, IngressHTTPSPort: 9443}, "https://a.example.com"},
		{"listen port", apiclient.IngressSettingsResource{IngressHTTPSPort: 9443}, "https://a.example.com:9443"},
		{"default port", apiclient.IngressSettingsResource{IngressHTTPSPort: 443}, "https://a.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domainURL("a.example.com", tt.in); got != tt.want {
				t.Errorf("domainURL() = %q, want %q", got, tt.want)
			}
		})
	}
}
