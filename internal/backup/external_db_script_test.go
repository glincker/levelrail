package backup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestExternalMongoDumpKeepsThePasswordOffTheCommandLine(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	script, err := ExternalDumpScript(store.EngineMongoDB)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fake := "#!/bin/sh\necho \"ARGS $*\"\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --config ]; then cat \"$2\"; echo \"FILE $2\"; fi; shift; done\n"
	if err := os.WriteFile(filepath.Join(dir, "mongodump"), []byte(fake), 0o700); err != nil { //nolint:gosec // must be executable
		t.Fatal(err)
	}
	cmd := exec.Command(sh, "-c", script) //nolint:gosec // our own script
	cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "TMPDIR=" + dir, "EXT_HOST=h", "EXT_PORT=1", "EXT_USER=u", "EXT_PASSWORD=it's: a #1"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	args, rest, _ := strings.Cut(string(out), "\n")
	if strings.Contains(args, "a #1") || !strings.Contains(rest, "password: 'it''s: a #1'\n") {
		t.Fatalf("output = %s", out)
	}
	_, file, _ := strings.Cut(strings.TrimSpace(rest), "FILE ")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("password file %q left behind: %v", file, err)
	}
}
