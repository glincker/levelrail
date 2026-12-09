package dbupgrade

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestHealthCommand_SearchEngines(t *testing.T) {
	tests := []struct {
		engine, shell, keyRef, path string
	}{
		{store.EngineMeilisearch, "sh", `"$MEILI_MASTER_KEY"`, "/version"},
		{store.EngineQdrant, "bash", `"$QDRANT__SERVICE__API_KEY"`, "get 6333 /"},
		{store.EngineTypesense, "bash", `"$TYPESENSE_API_KEY"`, "/debug"},
		{store.EngineMemcached, "bash", "", "STAT version"},
	}
	for _, tc := range tests {
		t.Run(tc.engine, func(t *testing.T) {
			cmd, err := HealthCommand(tc.engine)
			if err != nil {
				t.Fatal(err)
			}
			if cmd[0] != tc.shell || !strings.Contains(cmd[2], tc.keyRef) || !strings.Contains(cmd[2], tc.path) || !strings.Contains(cmd[2], `echo "$v"`) {
				t.Fatalf("health command = %q", cmd)
			}
		})
	}
}

func TestHealthCommand_KeyDBFindsItsClient(t *testing.T) {
	cmd, err := HealthCommand(store.EngineKeyDB)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd[2], "command -v redis-cli || command -v keydb-cli") || strings.Contains(cmd[2], "$(redis-cli") {
		t.Fatalf("health command = %q", cmd)
	}
}

func TestHealthCommand_DragonflyNeedsNoCLI(t *testing.T) {
	cmd, err := HealthCommand(store.EngineDragonfly)
	if err != nil {
		t.Fatal(err)
	}
	if cmd[0] != "bash" || !strings.Contains(cmd[2], "/dev/tcp/127.0.0.1/6379") || !strings.Contains(cmd[2], "REDISCLI_AUTH") {
		t.Fatalf("health command = %q", cmd)
	}
}
