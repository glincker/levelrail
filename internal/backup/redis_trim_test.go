package backup

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedisTrimMarker(t *testing.T) {
	rdb := append(append([]byte("REDIS0012"), bytes.Repeat([]byte{'x'}, 40)...), 0xff, 1, 2, 3, 4, 5, 6, 7, 8)
	marker := []byte(strings.Repeat("0a1b2c3d", 5))
	for name, in := range map[string][]byte{"with marker": append(bytes.Clone(rdb), marker...), "clean": rdb} {
		path := filepath.Join(t.TempDir(), "dump.rdb")
		if err := os.WriteFile(path, in, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh")
		cmd.Stdin = strings.NewReader(`fail() { exit 1; }; ` + redisTrimMarker)
		cmd.Env = append(os.Environ(), "f="+path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		got, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, rdb) {
			t.Errorf("%s: got %d bytes, want %d", name, len(got), len(rdb))
		}
	}
}
