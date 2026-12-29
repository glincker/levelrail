package backup

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClickhouseDumpFailsWhenTablesCannotBeListed(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "clickhouse-client"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { //nolint:gosec // must be executable
		t.Fatal(err)
	}
	cmd := exec.Command(sh, clickhouseDumpCmd[1:]...) //nolint:gosec // our own script
	cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "CLICKHOUSE_USER=u", "CLICKHOUSE_DB=d"}
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("dump succeeded with output %q", out)
	}
}
