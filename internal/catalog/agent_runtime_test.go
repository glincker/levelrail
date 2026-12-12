package catalog

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
)

// Agent runtimes hold model keys and run tools, so none may publish a host port and each carries guardrails.
func TestAgentRuntimeTemplatesArePrivateWithGuardrails(t *testing.T) {
	for _, id := range []string{"openclaw", "hermes-agent"} {
		tpl, ok := TemplateByID(id)
		if !ok || tpl.Manifest == nil || tpl.Manifest.AgentRuntime == nil {
			t.Fatalf("%s missing or has no agent_runtime block", id)
		}
		f, err := compose.Parse([]byte(tpl.Compose))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		for name, svc := range f.Services {
			for _, p := range svc.Ports {
				if p.HostPort > 0 {
					t.Errorf("%s/%s publishes host port %d", id, name, p.HostPort)
				}
			}
			if strings.TrimSpace(string(svc.MemLimit)) == "" {
				t.Errorf("%s/%s has no mem_limit", id, name)
			}
		}
	}
}

func TestAgentRuntimeValidation(t *testing.T) {
	good := AgentRuntime{EgressMode: "allowlist", EgressAllow: []AgentEgressHost{{Host: "api.example.com", Port: 443}}, SecretsNote: "n", MemoryLimitBytes: 1}
	if errs := (Manifest{AgentRuntime: &good}).validateAgentRuntime(); len(errs) != 0 {
		t.Fatalf("good block rejected: %v", errs)
	}
	for name, mut := range map[string]func(a *AgentRuntime){
		"open mode":  func(a *AgentRuntime) { a.EgressMode = "open" },
		"no hosts":   func(a *AgentRuntime) { a.EgressAllow = nil },
		"wildcard":   func(a *AgentRuntime) { a.EgressAllow = []AgentEgressHost{{Host: "*.example.com", Port: 443}} },
		"bare tld":   func(a *AgentRuntime) { a.EgressAllow = []AgentEgressHost{{Host: "localhost", Port: 443}} },
		"bad port":   func(a *AgentRuntime) { a.EgressAllow = []AgentEgressHost{{Host: "a.example.com", Port: 0}} },
		"no note":    func(a *AgentRuntime) { a.SecretsNote = " " },
		"no mem cap": func(a *AgentRuntime) { a.MemoryLimitBytes = 0 },
	} {
		a := good
		mut(&a)
		if len((Manifest{AgentRuntime: &a}).validateAgentRuntime()) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
