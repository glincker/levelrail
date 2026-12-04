package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const twoUsers = `services:
  web:
    image: nginx:1.27
    volumes: ["data:/data"]
  worker:
    image: nginx:1.27
    volumes: ["data:/data"]
volumes:
  data:
`

func TestSharedVolumeWarnings(t *testing.T) {
	got := sharedVolumeWarnings("x", []byte(twoUsers))
	if len(got) != 1 || !strings.Contains(got[0].Message, "web, worker") {
		t.Fatalf("unmarked shared volume: got %+v", got)
	}
	marked := twoUsers + "    x-levelrail-shared: true\n"
	if got := sharedVolumeWarnings("x", []byte(marked)); len(got) != 0 {
		t.Fatalf("marked volume warned: %+v", got)
	}
}

func TestSharedVolumeWarningsPrintedNotFailing(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "x")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(twoUsers), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run(root, "", false, false, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errOut.String(), "warning: ") {
		t.Fatalf("no warning printed: %q", errOut.String())
	}
}

func TestSharedVolumeTemplatesStayMarked(t *testing.T) {
	for _, id := range []string{"argilla", "authentik", "automatisch", "openproject", "sitewatcher", "sure"} {
		body, err := os.ReadFile(filepath.Join("../../registry/templates", id, "compose.yaml")) //nolint:gosec // fixed test paths
		if err != nil {
			t.Fatal(err)
		}
		if got := sharedVolumeWarnings(id, body); len(got) != 0 {
			t.Errorf("%s: %+v", id, got)
		}
	}
}
