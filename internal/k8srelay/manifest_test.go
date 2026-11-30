package k8srelay

import (
	"os"
	"strings"
	"testing"
)

func testManifestInput() ManifestInput {
	return ManifestInput{
		Cluster: "edge", Image: "registry.example/agent@sha256:" + strings.Repeat("a", 64),
		ControlPlaneAddr: "cp.example.com:9443", CAFingerprint: "ab12", JoinToken: "PLACEHOLDER-TOKEN",
		Config: Config{Namespaces: []string{"apps"}, Writes: true},
	}
}

func TestRenderManifestGolden(t *testing.T) {
	got, err := RenderManifest(testManifestInput())
	if err != nil {
		t.Fatal(err)
	}
	const golden = "testdata/agent_manifest.golden.yaml"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		_ = os.WriteFile(golden, []byte(got), 0o600)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("manifest differs from %s", golden)
	}
	for _, need := range []string{"type: Recreate", "replicas: 1", "readOnlyRootFilesystem: true"} {
		if !strings.Contains(got, need) {
			t.Errorf("missing %q", need)
		}
	}
}

func TestRenderManifestRefusals(t *testing.T) {
	for name, mut := range map[string]func(*ManifestInput){
		"tag image":    func(in *ManifestInput) { in.Image = "registry.example/agent:latest" },
		"agent ns":     func(in *ManifestInput) { in.Config.Namespaces = []string{AgentNamespace} },
		"yaml token":   func(in *ManifestInput) { in.JoinToken = "a\nb: c" },
		"no namespace": func(in *ManifestInput) { in.Config.Namespaces = nil },
	} {
		in := testManifestInput()
		mut(&in)
		if _, err := RenderManifest(in); err == nil {
			t.Errorf("%s: want refusal", name)
		}
	}
}

func TestConfigRefusesReservedNamespaces(t *testing.T) {
	for _, ns := range []string{"kube-system", "kube-public", "kube-node-lease"} {
		if err := (Config{Namespaces: []string{ns}}).Validate(); err == nil {
			t.Errorf("%s accepted", ns)
		}
	}
	if err := (Config{Namespaces: []string{"default", "apps"}}).Validate(); err != nil {
		t.Errorf("ordinary namespaces refused: %v", err)
	}
}
