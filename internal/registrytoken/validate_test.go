package registrytoken

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateACRHost(t *testing.T) {
	for _, h := range []string{"demo.azurecr.io", "My-Reg.azurecr.io", "demo.azurecr.cn", "demo.azurecr.us", "demo.eastus.geo.azurecr.io"} {
		if err := ValidateACRHost(h); err != nil {
			t.Errorf("%q refused: %v", h, err)
		}
	}
	for _, h := range []string{
		"", "azurecr.io", ".azurecr.io", "demo.azurecr.io.evil.example", "evilazurecr.io", "demo.azurecr.io.", "demo.azurecr.io:443",
		"user@demo.azurecr.io", "demo.azurecr.io@evil.example", "evil.example/demo.azurecr.io", "evil.example#.azurecr.io",
		"evil.example?.azurecr.io", "https://demo.azurecr.io", "demo.azurecr.io/path", " demo.azurecr.io", "demo.azurecr.io\n",
		"demo..azurecr.io", "127.0.0.1", "169.254.169.254", "[::1]", "demo.example.com", "demo.azurecr.\u0130o", "\u212a.azurecr.io",
	} {
		if err := ValidateACRHost(h); err == nil {
			t.Errorf("%q accepted", h)
		}
	}
}

func TestACRMintRefusesOtherHostWithoutRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	}))
	defer srv.Close()
	m := &ACR{Client: srv.Client(), LoginBase: srv.URL, ExchangeBase: srv.URL}
	_, err := m.Mint(context.Background(),
		`{"tenant_id":"t","client_id":"c","client_secret":"x","subscription_id":"s","resource_group":"rg"}`,
		Config{RegistryHost: "demo.azurecr.io.evil.example"})
	if err == nil {
		t.Fatal("expected refusal")
	}
}

func TestDefaultACRClientKeepsRedirectsOff(t *testing.T) {
	c := DefaultMinters(0)[PresetACR].(*ACR).Client
	if c.CheckRedirect == nil || !errors.Is(c.CheckRedirect(nil, nil), http.ErrUseLastResponse) {
		t.Fatal("redirects must not be followed")
	}
}
