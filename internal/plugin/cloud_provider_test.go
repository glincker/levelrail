package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func cloudManifest(extra string) []byte {
	return []byte("api_version: 1\nname: fakecloud\ndisplay_name: Fake cloud\nversion: 1.0.0\nkind: cloud_provider\npublisher: Example Org\n" +
		"image: registry.example.com/team/fakecloud@" + testDigest + "\nabilities: []\ncontract_version: 1\n" +
		"outbound_hosts: [api.fakecloud.example]\n" + extra)
}

func TestCloudProviderManifestRules(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"valid", cloudManifest("credential_fields:\n  - {name: token, label: API token, secret: true, required: true}\n"), ""},
		{"valid without fields", cloudManifest(""), ""},
		{"no hosts", []byte(strings.Replace(string(cloudManifest("")), "outbound_hosts: [api.fakecloud.example]\n", "", 1)), "at least one outbound host"},
		{"wildcard", []byte(strings.Replace(string(cloudManifest("")), "api.fakecloud.example", "\"*.fakecloud.example\"", 1)), "wildcards"},
		{"newer contract", []byte(strings.Replace(string(cloudManifest("")), "contract_version: 1", "contract_version: 3", 1)), "newer"},
		{"prepare needs contract 2", cloudManifest("readiness:\n  prepare_account: true\n"), "contract_version 2"},
		{"prepare declared on contract 2", []byte(strings.Replace(string(cloudManifest("readiness:\n  prepare_account: true\n")), "contract_version: 1", "contract_version: 2", 1)), ""},
		{"missing contract", []byte(strings.Replace(string(cloudManifest("")), "contract_version: 1\n", "", 1)), "contract_version"},
		{"duplicate field", cloudManifest("credential_fields:\n  - {name: token}\n  - {name: token}\n"), "twice"},
		{"empty field name", cloudManifest("credential_fields:\n  - {name: \"\"}\n"), "credential"},
		{"fields on other kind", append(dnsManifest("[read]"), []byte("contract_version: 1\n")...), "need kind"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseManifest(c.raw)
			if c.want == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error with %q, got %v", c.want, err)
			}
		})
	}
}

func TestCloudProviderNewerContractIsTyped(t *testing.T) {
	_, err := ParseManifest([]byte(strings.Replace(string(cloudManifest("")), "contract_version: 1", "contract_version: 9", 1)))
	var cv *ContractVersionError
	var inv *InvalidError
	if !errors.As(err, &cv) || cv.Got != 9 || !errors.As(err, &inv) {
		t.Fatalf("want typed contract error, got %v", err)
	}
}

func TestOtherKindsUnchanged(t *testing.T) {
	if _, err := ParseManifest(manifestYAML("[read]")); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseManifest(dnsManifest("[read]")); err != nil {
		t.Fatal(err)
	}
}

func TestCloudProviderInstallGates(t *testing.T) {
	ctx := context.Background()
	experimental.Set(experimental.Plugins)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })

	h := newHarness(t)
	if _, err := h.m.Install(ctx, h.request(cloudManifest("")), "admin"); err == nil || !strings.Contains(err.Error(), "proxy") {
		t.Fatalf("open egress must be refused, got %v", err)
	}
	h.m.cfg.EgressMode = EgressProxy
	experimental.Set()
	if _, err := h.m.Install(ctx, h.request(cloudManifest("")), "admin"); err == nil || !strings.Contains(err.Error(), "experimental") {
		t.Fatalf("flag off must be refused, got %v", err)
	}
	experimental.Set(experimental.Plugins)
	if _, err := h.m.Install(ctx, h.request(cloudManifest("")), "admin"); err != nil {
		t.Fatalf("proxy plus flag should install: %v", err)
	}
}

func TestCloudProviderServiceDescriptor(t *testing.T) {
	svc := pluginpb.File_proto_plugin_v1_plugin_proto.Services().ByName("CloudProviderService")
	if svc == nil {
		t.Fatal("CloudProviderService missing")
	}
	for _, rpc := range []string{"DescribeProvider", "ValidateCredential", "ListRegions", "ListSizes", "ListImages", "CreateServer", "GetServer", "DeleteServer", "ListServersByTag", "EnsureFirewall"} {
		if svc.Methods().ByName(protoreflect.Name(rpc)) == nil {
			t.Errorf("rpc %s missing", rpc)
		}
	}
}

func TestCloudProviderReservedIDsAreRefusedAtInstall(t *testing.T) {
	ctx := context.Background()
	experimental.Set(experimental.Plugins)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })

	h := newHarness(t)
	h.m.cfg.EgressMode = EgressProxy
	h.m.SetReservedCloudIDs([]string{"fakecloud", "hetzner"})
	if _, err := h.m.Install(ctx, h.request(cloudManifest("")), "admin"); err == nil || !strings.Contains(err.Error(), "built in provider id") {
		t.Fatalf("a built in id must be refused, got %v", err)
	}
	h.m.SetReservedCloudIDs([]string{"hetzner"})
	if _, err := h.m.Install(ctx, h.request(cloudManifest("")), "admin"); err != nil {
		t.Fatalf("an unreserved id installs: %v", err)
	}
}
