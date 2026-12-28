package cliupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/kit/upgrade"
)

// Desktop and kit releases share the release list, so anything that takes "the newest" must skip them.
func TestReleaseListConsumersSkipNonProductTags(t *testing.T) {
	if upgrade.IsProductTag("desktop/v9.9.9") {
		t.Fatal("a desktop tag must not count as a product release")
	}
	for file, guard := range map[string]string{
		".github/workflows/release-verify.yml": `select(startswith("v"))`,
		".github/workflows/release-please.yml": `select(startswith("v"))`,
		"scripts/npm-bootstrap.sh":             `select(startswith("v"))`,
		"scripts/upgrade-matrix.sh":            `case "$t" in v*) ;; *) continue ;; esac`,
		"scripts/install-agent.sh":             `grep -m1 '^v[0-9][^/]*$'`,
	} {
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(file)))
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !strings.Contains(string(b), guard) {
			t.Errorf("%s no longer filters the release list to v tags (want %q)", file, guard)
		}
	}
}
