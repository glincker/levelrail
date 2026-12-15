package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
)

func TestDropIngressSnapshotRemovesFileAndToleratesMissing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ingressdriver.SnapshotFilename)
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := dropIngressSnapshot(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("snapshot still present: %v", err)
	}
	if err := dropIngressSnapshot(dir); err != nil {
		t.Fatalf("missing snapshot must be fine: %v", err)
	}
}

func TestOrphanHintCountsAppsMissingFromDatabase(t *testing.T) {
	n := unownedContainers([]string{
		application.ContainerName("keep", "img:1", ""),
		application.ContainerName("gone", "img:1", ""),
		application.ContainerName("gone", "img:1", "") + "-r1",
	}, map[string]bool{"keep": true})
	if n != 2 {
		t.Fatalf("count = %d, want 2", n)
	}
	if h := orphanHint(2); !strings.Contains(h, "2 container(s)") || !strings.Contains(h, "containers orphans") {
		t.Fatalf("hint = %q", h)
	}
	if orphanHint(0) != "" || !strings.Contains(orphanHint(-1), "containers orphans") {
		t.Fatal("zero must be silent and unknown must still point at the command")
	}
}
