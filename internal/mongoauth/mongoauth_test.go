package mongoauth

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestConfigFileHoldsThePasswordOnlyWhileTheShellRuns(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	cmd := exec.Command(sh, "-c", ConfigFile("SRC_PASSWORD")+`ls -l "$MONGO_CONF"; cat "$MONGO_CONF"`) //nolint:gosec // our own script
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + dir, "SRC_PASSWORD=it's: a #1"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.HasPrefix(string(out), "-rw-------") || !strings.Contains(string(out), "password: 'it''s: a #1'\n") {
		t.Fatalf("output = %s", out)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Fatalf("left behind: %v %v", left, err)
	}
}
