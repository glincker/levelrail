package importplan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScanEnvReads(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"a.ts":              "const {REDIS_URL, PORT: p = 3} = process.env\nprocess.env.API_KEY; process.env['SALT']\n",
		"b.py":              "os.environ.get('PY_ONE'); os.getenv(\"PY_TWO\")\n",
		"c.go":              `os.Getenv("GO_ONE"); os.LookupEnv("GO_TWO")`,
		"d.rb":              "ENV.fetch('RB_ONE'); ENV['RB_TWO']",
		"e.php":             "env('PHP_ONE'); $_ENV['PHP_TWO']",
		"compose.yaml":      "x: ${FROM_COMPOSE}",
		"node_modules/x.js": "process.env.SKIPPED",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ScanEnvReads(dir, []string{"FROM_COMPOSE", "NOWHERE"}, EnvScanLimits{MaxFiles: 100, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range got.Reads {
		keys = append(keys, r.Key)
	}
	want := []string{"API_KEY", "GO_ONE", "GO_TWO", "PHP_ONE", "PHP_TWO", "PORT", "PY_ONE", "PY_TWO", "RB_ONE", "RB_TWO", "REDIS_URL", "SALT"}
	if !slices.Equal(keys, want) {
		t.Fatalf("reads = %v", keys)
	}
	if !got.Mentioned["FROM_COMPOSE"] || got.Mentioned["NOWHERE"] || got.Truncated {
		t.Fatalf("mentions = %v truncated=%v", got.Mentioned, got.Truncated)
	}
}
