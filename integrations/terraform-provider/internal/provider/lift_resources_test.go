package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNewResourceSecretsAreSensitive(t *testing.T) {
	for _, tc := range []struct {
		res   resource.Resource
		attrs []string
	}{
		{NewMonitorResource(), []string{"ping_path"}},
		{NewRegistryCredentialResource(), []string{"password"}},
		{NewLogDrainResource(), []string{"target", "header_value", "token"}},
	} {
		var sr resource.SchemaResponse
		tc.res.Schema(context.Background(), resource.SchemaRequest{}, &sr)
		for _, name := range tc.attrs {
			if !sr.Schema.Attributes[name].IsSensitive() {
				t.Errorf("%T.%s is not sensitive", tc.res, name)
			}
		}
	}
}

func TestRegistryCredentialReadKeepsPassword(t *testing.T) {
	m := registryCredentialModel{Password: types.StringValue("secret")}
	m.fromWire(wireRegistryCredential{ID: "c1", Name: "ghcr", RegistryHost: "ghcr.io", Username: "u"})
	if m.Password.ValueString() != "secret" || m.ID.ValueString() != "c1" {
		t.Fatalf("model = %+v", m)
	}
}

func TestMonitorFromWireDefaultsToEnabled(t *testing.T) {
	var m monitorModel
	m.fromWire(wireMonitor{ID: "m1", Name: "site", Kind: "http"})
	if !m.Enabled.ValueBool() {
		t.Fatal("a monitor without an enabled field reads as enabled")
	}
}
