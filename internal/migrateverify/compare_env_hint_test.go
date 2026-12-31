package migrateverify

import (
	"strings"
	"testing"
)

func TestMissingEnvFixNamesEnvSetCommand(t *testing.T) {
	got := Compare(Source{Platform: "coolify", Apps: []SourceApp{{ID: "1", Name: "web", EnvKeys: []string{"DB_URL"}}}},
		Target{Apps: []TargetApp{{Name: "web", SourceKey: "coolify:1"}}})
	d, ok := find(got.Differences, CatEnv, "DB_URL")
	if !ok || !strings.Contains(d.Fix, "env set web DB_URL=VALUE") || strings.Contains(d.Fix, "apps env") {
		t.Fatalf("fix hint = %q, want the env set command", d.Fix)
	}
}
