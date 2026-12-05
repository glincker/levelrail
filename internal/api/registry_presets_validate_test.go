package api

import "testing"

func TestRegistryPresetRequestHosts(t *testing.T) {
	for _, h := range []string{"demo.azurecr.io.evil.example", "u@demo.azurecr.io", "demo.azurecr.io:5000", "demo.azurecr.io.", "10.0.0.1"} {
		if err := validateRegistryPresetRequest(registryPresetRequest{Preset: "acr", RegistryHost: h}); err == nil {
			t.Errorf("%q accepted", h)
		}
	}
	if err := validateRegistryPresetRequest(registryPresetRequest{Preset: "acr", RegistryHost: "demo.azurecr.io"}); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryPresetRequestRegion(t *testing.T) {
	for _, r := range []string{"evil.example/", "u@host", "us-east-1:443", "us-east-1.", "10.0.0.1"} {
		if err := validateRegistryPresetRequest(registryPresetRequest{Preset: "ecr", Region: r}); err == nil {
			t.Errorf("%q accepted", r)
		}
	}
	for _, r := range []string{"", "eu-west-1"} {
		if err := validateRegistryPresetRequest(registryPresetRequest{Preset: "ecr", Region: r}); err != nil {
			t.Errorf("%q: %v", r, err)
		}
	}
}
