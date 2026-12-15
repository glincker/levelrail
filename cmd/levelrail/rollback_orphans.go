package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// dropIngressSnapshot removes the saved route table so the restarted server
// builds it from the restored database instead of serving routes of apps that no longer exist.
func dropIngressSnapshot(dataDir string) error {
	// ref: 1a883d3afb24
	err := os.Remove(filepath.Join(dataDir, ingressdriver.SnapshotFilename))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove ingress route snapshot: %w", err)
	}
	return nil
}

// unownedContainers counts container names that belong to an app missing from services.
func unownedContainers(names []string, services map[string]bool) int {
	n := 0
	for _, name := range names {
		if svc, ok := application.ParseContainerName(name); ok && !services[svc] {
			n++
		}
	}
	return n
}

// orphanHint is the line printed after a restore rollback; count < 0 means it could not be counted.
func orphanHint(count int) string {
	const review = "review them with: levelrail-cli containers orphans"
	switch {
	case count < 0:
		return "Apps created after the restored backup may have left containers running. " + review
	case count == 0:
		return ""
	}
	return fmt.Sprintf("%d container(s) of this instance have no app in the restored database (nothing was removed); %s", count, review)
}

// countOrphanedContainers reads the restored database and the local Docker
// containers carrying this instance's label. It returns -1 when either is unavailable.
func countOrphanedContainers(ctx context.Context, live string) int {
	db, err := store.Open(ctx, live)
	if err != nil {
		return -1
	}
	defer func() { _ = db.Close() }()
	id, err := db.GetOrCreateInstanceID(ctx)
	if err != nil || id == "" {
		return -1
	}
	svcs, err := db.ListDesiredServices(ctx)
	if err != nil {
		return -1
	}
	known := make(map[string]bool, len(svcs))
	for _, s := range svcs {
		known[s.Name] = true
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "ps", "-a", "--filter", "label="+spec.InstanceLabelKey+"="+id, "--format", "{{.Names}}") //nolint:gosec // fixed argv, label comes from this instance's own database
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return -1
	}
	return unownedContainers(strings.Fields(out.String()), known)
}

func printOrphanHint(w io.Writer, count int) {
	if line := orphanHint(count); line != "" {
		_, _ = fmt.Fprintln(w, line)
	}
}
