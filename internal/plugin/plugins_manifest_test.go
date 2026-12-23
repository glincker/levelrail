package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

// Every shipped plugin.yaml must pass the same validator install uses.
func TestEveryShippedPluginManifestParses(t *testing.T) {
	paths, err := filepath.Glob("../../plugins/*/plugin.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no plugin manifests found: %v", err)
	}
	for _, p := range paths {
		name := filepath.Base(filepath.Dir(p))
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(p) //nolint:gosec // glob of repo manifests
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseManifest(raw); err != nil {
				t.Fatalf("plugin %s: %v", name, err)
			}
		})
	}
}
