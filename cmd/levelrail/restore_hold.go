package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/integrity"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
)

const localContainerListTimeout = 10 * time.Second

// listLocalContainers is a variable so tests never talk to a Docker daemon.
var listLocalContainers = func(ctx context.Context) ([]docker.ContainerState, error) {
	cli, err := docker.NewClient()
	if err != nil {
		return nil, err
	}
	defer func() { _ = cli.Close() }()
	return cli.ListByPrefix(ctx, "")
}

// restoreHold is the after restore marker of one restore run.
type restoreHold struct {
	dataDir string
	hadDB   bool
	undo    func() error
}

// openHold leaves the marker before the restored database goes live, so a crash in between can never
// start that database without it. No marker means no restore.
func openHold(dataDir, kind string, backupAt *time.Time) (*restoreHold, error) {
	// ref: 30ab3037d64a
	h := &restoreHold{dataDir: dataDir, hadDB: hasDatabase(dataDir)}
	undo, err := orphans.OpenHold(dataDir, kind, backupAt, time.Now())
	if err != nil {
		return nil, fmt.Errorf("nothing was restored: %w", err)
	}
	h.undo = undo
	return h, nil
}

func hasDatabase(dataDir string) bool {
	_, err := os.Stat(filepath.Join(dataDir, storeFilename)) //nolint:gosec // G703: the operator's own data dir joined with a fixed file name
	return err == nil
}

// failed takes the marker back after a failed restore. A database that went missing on the way keeps
// it: nobody knows yet what will be put there. It is safe on a nil receiver.
func (h *restoreHold) failed() error {
	if h == nil || h.hadDB != hasDatabase(h.dataDir) {
		return nil
	}
	if err := h.undo(); err != nil {
		return fmt.Errorf("the restore marker stays open, close it in the dashboard: %w", err)
	}
	return nil
}

// swapWithHold runs swap behind the marker.
func swapWithHold(dataDir, kind string, backupAt *time.Time, swap func() error) (*restoreHold, error) {
	h, err := openHold(dataDir, kind, backupAt)
	if err != nil {
		return nil, err
	}
	if err := swap(); err != nil {
		return nil, errors.Join(err, h.failed())
	}
	return h, nil
}

// applyStagedRestore is integrity.ApplyPending behind the after restore marker.
func applyStagedRestore(ctx context.Context, dataDir string) (*integrity.Applied, error) {
	p, err := integrity.ReadPending(dataDir)
	if err != nil || p == nil {
		// ApplyPending clears an unreadable stage itself and changes no database.
		return integrity.ApplyPending(ctx, dataDir, storeFilename, time.Now())
	}
	hold, err := openHold(dataDir, orphans.HoldKindStaged, backupTimeFromName(p.Name))
	if err != nil {
		// A stage left behind would swap the database on some restart weeks from now.
		if cerr := integrity.ClearPending(dataDir); cerr != nil {
			return nil, errors.Join(err, fmt.Errorf("the restore is still staged and runs on a later start, remove it by hand: %w", cerr))
		}
		return nil, fmt.Errorf("%w; the staged restore was dropped, stage it again", err)
	}
	applied, err := integrity.ApplyPending(ctx, dataDir, storeFilename, time.Now())
	if err != nil {
		return applied, errors.Join(err, hold.failed())
	}
	return applied, nil
}

// backupTimeFromName reads the time out of a local snapshot's name, nil for any other file.
func backupTimeFromName(name string) *time.Time {
	base := filepath.Base(name)
	if !cpbackup.ValidName(base) {
		return nil
	}
	at, err := time.Parse("20060102T150405Z", strings.TrimSuffix(strings.TrimPrefix(base, "levelrail-"), ".db"))
	if err != nil {
		return nil
	}
	return &at
}

// backupTimeOf falls back to when the file was written, for archives this server wrote itself.
func backupTimeOf(path string) *time.Time {
	if at := backupTimeFromName(path); at != nil {
		return at
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	at := st.ModTime().UTC()
	return &at
}

// knownNames is what one database file knows: its instance, apps and databases.
type knownNames struct {
	instanceID      string
	apps, databases map[string]bool
}

// readKnownNames reads a database file read-only, so nothing is migrated.
func readKnownNames(ctx context.Context, path string) (knownNames, error) {
	id, apps, err := readRestoredServices(ctx, path)
	if err != nil {
		return knownNames{}, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return knownNames{}, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT name FROM desired_databases`)
	if err != nil {
		return knownNames{}, err
	}
	defer func() { _ = rows.Close() }()
	databases := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return knownNames{}, err
		}
		databases[name] = true
	}
	return knownNames{instanceID: id, apps: apps, databases: databases}, rows.Err()
}

// unknownContainers keeps this instance's containers whose app or database is not in known.
func unknownContainers(all []docker.ContainerState, known knownNames) []docker.ContainerState {
	var out []docker.ContainerState
	for _, c := range all {
		if known.instanceID == "" || c.Labels[spec.InstanceLabelKey] != known.instanceID {
			continue
		}
		if app, ok := application.ParseContainerName(c.Name); ok {
			if !known.apps[app] {
				out = append(out, c)
			}
			continue
		}
		if name, ok := strings.CutPrefix(c.Name, "db-"); ok && !known.databases[name] {
			out = append(out, c)
		}
	}
	return out
}

// newerContainers keeps this instance's containers created after the backup, for a backup that is still encrypted.
func newerContainers(all []docker.ContainerState, instanceID string, backupAt time.Time) []docker.ContainerState {
	var out []docker.ContainerState
	for _, c := range all {
		if instanceID != "" && c.Labels[spec.InstanceLabelKey] == instanceID && c.Created.After(backupAt) {
			out = append(out, c)
		}
	}
	return out
}

// printUnknownContainers lists what runs here and is missing from the database file at dbPath.
func printUnknownContainers(ctx context.Context, w io.Writer, dbPath string, dryRun bool) {
	ctx, cancel := context.WithTimeout(ctx, localContainerListTimeout)
	defer cancel()
	known, err := readKnownNames(ctx, dbPath)
	var all []docker.ContainerState
	if err == nil {
		all, err = listLocalContainers(ctx)
	}
	printRestoreContainers(w, unknownContainers(all, known), err, "that this backup does not know", dryRun)
}

// printNewerContainers lists what was created here after an encrypted backup was taken.
func printNewerContainers(ctx context.Context, w io.Writer, live string, backupAt time.Time) {
	ctx, cancel := context.WithTimeout(ctx, localContainerListTimeout)
	defer cancel()
	id, _, err := readRestoredServices(ctx, live)
	var all []docker.ContainerState
	if err == nil {
		all, err = listLocalContainers(ctx)
	}
	printRestoreContainers(w, newerContainers(all, id, backupAt), err, "created after this backup", true)
}

func printRestoreContainers(w io.Writer, list []docker.ContainerState, err error, what string, dryRun bool) {
	switch {
	case err != nil:
		_, _ = fmt.Fprintln(w, "The containers on this server could not be compared with the backup.")
	case len(list) == 0:
		_, _ = fmt.Fprintf(w, "No containers on this server %s.\n", what)
	default:
		_, _ = fmt.Fprintf(w, "Containers on this server %s: %d\n", what, len(list))
		for _, c := range list {
			_, _ = fmt.Fprintf(w, "  %s  %s\n", c.Name, c.Image)
		}
	}
	_, _ = fmt.Fprintln(w, "This covers this server only. Other servers are listed once the control plane runs.")
	if dryRun {
		return
	}
	_, _ = fmt.Fprintln(w, "Nothing is removed until you decide. After the start, review them in the dashboard under Settings, Containers, or with: levelrail-cli containers after-restore list")
}
