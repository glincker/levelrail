package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentContextCarriesNamesNotValues(t *testing.T) {
	svc := store.DesiredService{
		Env:       map[string]string{"API_KEY": "s3cr3t-value-123", "B": "2"},
		SecretEnv: []store.SecretEnvRef{{Name: "DB_PASSWORD"}},
	}
	md := renderAgentContext(agentContextResponse{App: "web", EnvNames: agentEnvNames(svc), Build: agentContextBuild{
		Repo: repoWithoutUserinfo("https://bot:hunter2token@example.com/a/b.git"),
	}})
	for _, leak := range []string{"s3cr3t-value-123", "hunter2token"} {
		if strings.Contains(md, leak) {
			t.Fatalf("markdown leaks %q:\n%s", leak, md)
		}
	}
	for _, want := range []string{"API_KEY", "DB_PASSWORD", "example.com/a/b.git"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown lacks %q:\n%s", want, md)
		}
	}
}
