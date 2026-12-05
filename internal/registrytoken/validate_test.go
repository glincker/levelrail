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

func TestValidateAWSRegion(t *testing.T) {
	for _, r := range []string{"us-east-1", "ap-southeast-7", "us-gov-west-1", "cn-north-1", "us-isob-east-1", "eusc-de-east-1"} {
		if err := ValidateAWSRegion(r); err != nil {
			t.Errorf("%q refused: %v", r, err)
		}
	}
	for _, r := range []string{"", "us-east-1.evil.example", "evil.example/", "evil.example#", "u@evil", "us-east-1:443", "us-east-1.", "127.0.0.1", "US-EAST-1", "us-east-1\n"} {
		if err := ValidateAWSRegion(r); err == nil {
			t.Errorf("%q accepted", r)
		}
	}
}

func TestECRMintRefusesBadRegion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected request")
	}))
	defer srv.Close()
	e := &ECR{Client: srv.Client(), Endpoint: srv.URL}
	for secret, cfg := range map[string]Config{
		`{"access_key_id":"AKIATEST","secret_access_key":"s"}`:                          {Region: "evil.example/x"},
		`{"access_key_id":"AKIATEST","secret_access_key":"s","region":"evil.example#"}`: {},
	} {
		if _, err := e.Mint(context.Background(), secret, cfg); err == nil {
			t.Errorf("expected refusal for %+v", cfg)
		}
	}
}
