package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/glincker/levelrail/internal/docker"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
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
	// The release that runs now can be older than the after restore review, which then protects nothing.
	const review = "review them with: levelrail-cli containers orphans. A release without the after restore review " +
		"removes them after its grace period: start it with APP_ORPHAN_REAPER=off to keep them"
	switch {
	case count < 0:
		return "Apps created after the restored backup may have left containers running. " + review
	case count == 0:
		return ""
	}
	return fmt.Sprintf("%d container(s) of this instance have no app in the restored database (nothing was removed yet); %s", count, review)
}

// countOrphanedContainers reads the restored database read-only (store.Open
// would migrate it past the rolled-back release) and the local Docker
// containers carrying this instance's label. It returns -1 when either is unavailable.
func countOrphanedContainers(ctx context.Context, live string) int {
	id, known, err := readRestoredServices(ctx, live)
	if err != nil || id == "" {
		return -1
	}
	cli, err := docker.NewClient()
	if err != nil {
		return -1
	}
	defer func() { _ = cli.Close() }()
	list, err := cli.ListContainersByLabel(ctx, spec.InstanceLabelKey+"="+id)
	if err != nil {
		return -1
	}
	names := make([]string, 0, len(list))
	for _, c := range list {
		names = append(names, c.Name)
	}
	return unownedContainers(names, known)
}

// readRestoredServices returns the instance id and the service names without
// running migrations or writing to the database.
func readRestoredServices(ctx context.Context, live string) (string, map[string]bool, error) {
	db, err := sql.Open("sqlite", "file:"+live+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = db.Close() }()
	var id string
	if err := db.QueryRowContext(ctx, `SELECT instance_id FROM instance_identity WHERE id = 1`).Scan(&id); err != nil {
		return "", nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT name FROM desired_services`)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = rows.Close() }()
	known := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", nil, err
		}
		known[name] = true
	}
	return id, known, rows.Err()
}

func printOrphanHint(w io.Writer, count int) {
	if line := orphanHint(count); line != "" {
		_, _ = fmt.Fprintln(w, line)
	}
}
