package dbupgrade

import (
	"os"
	"os/exec"
	"path/filepath"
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

func TestHealthCommand_ReportsTheEngineOwnVersion(t *testing.T) {
	for _, tc := range []struct{ engine, info, want string }{
		{store.EngineValkey, "redis_version:7.2.4\r\nvalkey_version:8.1.1\r\nrole:master", "8.1.1"},
		{store.EngineRedis, "redis_version:7.4.2\r\nrole:master", "7.4.2"},
		{store.EngineKeyDB, "redis_version:6.3.4\r\nrole:master", "6.3.4"},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			dir := t.TempDir()
			fake := "#!/bin/sh\nfor a; do last=$a; done\nif [ \"$last\" = PING ]; then echo PONG; else printf '" + strings.ReplaceAll(tc.info, "\r\n", `\r\n`) + "\\r\\n'; fi\n"
			if err := os.WriteFile(filepath.Join(dir, "redis-cli"), []byte(fake), 0o700); err != nil { //nolint:gosec // executable test stub
				t.Fatal(err)
			}
			cmd, err := HealthCommand(tc.engine)
			if err != nil {
				t.Fatal(err)
			}
			run := exec.Command(cmd[0], cmd[1:]...) //nolint:gosec // the script under test
			run.Env = []string{"PATH=" + dir + ":/usr/bin:/bin"}
			out, err := run.CombinedOutput()
			if err != nil {
				t.Fatalf("health script: %v: %s", err, out)
			}
			if got := parseHealthVersion(string(out)); got != tc.want {
				t.Fatalf("version = %q, want %q", got, tc.want)
			}
		})
	}
}
