package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintDNSProvider_Next(t *testing.T) {
	tests := []struct {
		name string
		in   apiclient.DNSHostDetection
		want string
	}{
		{"token provider", apiclient.DNSHostDetection{Provider: "hetzner", Connectable: true}, "next: lr dns providers add hetzner --key-file -\n"},
		{"other provider", apiclient.DNSHostDetection{Provider: "cloudflare", Connectable: true}, "next: lr dns providers help cloudflare\n"},
		{"connected", apiclient.DNSHostDetection{Provider: "hetzner", Connectable: true, Connected: true}, ""},
		{"not connectable", apiclient.DNSHostDetection{Provider: "manual"}, ""},
	}
	for _, tc := range tests {
		var out bytes.Buffer
		printDNSProvider(&out, "lr", tc.in)
		if tc.want == "" && strings.Contains(out.String(), "next:") || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: output = %q, want %q", tc.name, out.String(), tc.want)
		}
	}
}
