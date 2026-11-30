package runtimesettings

import (
	"context"
	"testing"
)

func TestDomainConnectSettingsDefaultsOff(t *testing.T) {
	want := map[string]string{
		KeyDomainConnectEnabled:       "false",
		KeyDomainConnectSignerURL:     "",
		KeyDomainConnectProviderID:    "",
		KeyDomainConnectDiscoveryWait: "4s",
		KeyDomainConnectCacheTTL:      "1h",
		KeyDomainConnectFlowTTL:       "15m",
		KeyDomainConnectMaxResponse:   "65536",
		KeyDomainConnectStartRate:     "20",
	}
	seen := 0
	for _, d := range Definitions() {
		if v, ok := want[d.Key]; ok {
			seen++
			if d.Default != v {
				t.Errorf("%s default %q want %q", d.Key, d.Default, v)
			}
			if d.Apply != ApplyLive || d.Env == "" {
				t.Errorf("%s must be live with an env seed", d.Key)
			}
		}
	}
	if seen != len(want) {
		t.Fatalf("found %d of %d keys", seen, len(want))
	}
}

func TestDomainConnectSettingsEnvSeed(t *testing.T) {
	svc := New(newFakeStore(), envOf(map[string]string{
		"APP_DOMAINCONNECT_ENABLED":    "true",
		"APP_DOMAINCONNECT_SIGNER_URL": "https://signer.example.com/dc",
		"APP_DOMAINCONNECT_FLOW_TTL":   "5m",
	}))
	ctx := context.Background()
	if !svc.Bool(ctx, KeyDomainConnectEnabled) {
		t.Error("enabled seed ignored")
	}
	if got := svc.String(ctx, KeyDomainConnectSignerURL); got != "https://signer.example.com/dc" {
		t.Errorf("signer url = %q", got)
	}
}

func TestDomainConnectSignerURLCheck(t *testing.T) {
	for _, v := range []string{"http://signer.example.com", "ftp://x.example.com", "https://u:p@x.example.com", "https://x.example.com/?a=1", "http://localhost.example.com", "https://", "//x.example.com"} {
		if domainConnectSignerURLCheck(v) == nil {
			t.Errorf("%q accepted", v)
		}
	}
	for _, v := range []string{"", "https://signer.example.com/dc", "http://localhost:8788", "http://127.0.0.1:8788/dc"} {
		if err := domainConnectSignerURLCheck(v); err != nil {
			t.Errorf("%q refused: %v", v, err)
		}
	}
}

func TestDomainConnectProviderIDCheck(t *testing.T) {
	for _, v := range []string{"a b", "-x", "x/y", "x?y"} {
		if domainConnectProviderIDCheck(v) == nil {
			t.Errorf("%q accepted", v)
		}
	}
	for _, v := range []string{"", "provider.example.com"} {
		if err := domainConnectProviderIDCheck(v); err != nil {
			t.Errorf("%q refused: %v", v, err)
		}
	}
}
