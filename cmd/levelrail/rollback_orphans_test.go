package main

import (
	"context"
	"database/sql"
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

// The rollback CLI is newer than the restored database, so the orphan count
// must read it without migrating or writing anything.
func TestReadRestoredServicesLeavesDatabaseUntouched(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "levelrail.db")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE instance_identity (id INTEGER PRIMARY KEY, instance_id TEXT)`,
		`INSERT INTO instance_identity VALUES (1, 'inst-a')`,
		`CREATE TABLE desired_services (name TEXT)`,
		`INSERT INTO desired_services VALUES ('web'), ('api')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	before, err := os.ReadFile(p) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	id, known, err := readRestoredServices(ctx, p)
	if err != nil || id != "inst-a" || len(known) != 2 || !known["web"] || !known["api"] {
		t.Fatalf("id %q known %v err %v", id, known, err)
	}
	after, err := os.ReadFile(p) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("restored database changed while counting orphans")
	}
}
