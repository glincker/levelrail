package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppExportCompose_Live(t *testing.T) {
	cp := startLiveCP(t)
	if out, err := exec.CommandContext(context.Background(), "docker", "compose", "version").CombinedOutput(); err != nil {
		t.Skipf("docker compose is not available: %v: %s", err, out)
	}
	files := liveTarFiles(t, bytes.NewReader(liveExportBundle(t, cp, cp.name("export"))))

	dir := t.TempDir()
	for name, content := range files {
		if strings.Contains(content, liveBundleSecret) {
			t.Errorf("exported file %s holds the secret value", name)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	// The export documents its placeholders in .env.example; compose reads .env.
	if example, ok := files[".env.example"]; ok {
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(example), 0o600); err != nil {
			t.Fatalf("write env file: %v", err)
		}
	}

	cmd := exec.CommandContext(context.Background(), "docker", "compose", "-f", "docker-compose.yml", "config")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker compose config rejects the export: %v: %s", err, out)
	}
	if !strings.Contains(string(out), liveImage) {
		t.Errorf("resolved compose file does not name %s: %s", liveImage, out)
	}
	if strings.Contains(string(out), liveBundleSecret) {
		t.Error("resolved compose file holds the secret value")
	}
}
