package main

// Port 53 is required: Docker rejects a non-53 nameserver address at container start.

import (
	"context"
	"log/slog"
	"net/netip"
	"testing"
)

// TestContainerDNSAddr_EarlyReturns checks every branch that returns "" without touching the Docker client.
func TestContainerDNSAddr_EarlyReturns(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)

	tests := []struct {
		name    string
		meshCfg *meshSetup
	}{
		{name: "mesh disabled: nil meshSetup", meshCfg: nil},
		{name: "mesh enabled but dns server never bound an address", meshCfg: &meshSetup{}},
		{
			name: "dns server bound, but not on port 53",
			meshCfg: &meshSetup{
				dnsAddr: netip.MustParseAddrPort("0.0.0.0:5390"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := containerDNSAddr(context.Background(), nil, tt.meshCfg, logger)
			if got != "" {
				t.Errorf("containerDNSAddr() = %q, want \"\"", got)
			}
		})
	}
}

func TestMeshHubHostNeedsIP(t *testing.T) {
	for host, want := range map[string]bool{
		"":               false,
		"localhost":      false,
		"10.77.0.10":     false,
		"2001:db8::1":    false,
		"cp.example.com": true,
		"lrqa-cp":        true,
	} {
		if got := meshHubHostNeedsIP(host); got != want {
			t.Errorf("meshHubHostNeedsIP(%q) = %v, want %v", host, got, want)
		}
	}
}
