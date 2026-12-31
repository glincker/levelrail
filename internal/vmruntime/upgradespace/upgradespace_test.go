package upgradespace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	for name, tc := range map[string]struct {
		free    string
		wantErr string
	}{
		"enough":     {"Avail\n9000000000\n", ""},
		"too little": {"Avail\n2000000000\n", "nothing was changed"},
		"unreadable": {"Avail\n-\n", "measure free space"},
	} {
		run := func(_ context.Context, argv ...string) ([]byte, error) {
			if argv[0] == "sh" {
				return []byte("4000000000\t/d\n100\t/b\n4000000100\ttotal\n"), nil
			}
			return []byte(tc.free), nil
		}
		err := Check(context.Background(), run, "/var/lib/levelrail/data", "/usr/local/bin/x", none)
		if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSizeScriptSkipsMissingPaths(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs GNU du")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, paths := range [][]string{{dir, filepath.Join(dir, "missing")}, {filepath.Join(dir, "missing")}} {
		args := append([]string{"-c", sizeScript, "sh"}, paths...)
		if out, err := exec.Command("sh", args...).CombinedOutput(); err != nil { //nolint:gosec // test runs a fixed tool on temp paths
			t.Fatalf("%v: %v %s", paths, err, out)
		}
	}
}
