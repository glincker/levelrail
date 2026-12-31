package main

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

type backupAllRow struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// runBackupsTriggerAll starts a backup for every database, one request each, so
// one refusal does not stop the rest. targetID overrides each database's own target.
// A positive wait blocks until every started run ends or that long has passed.
func runBackupsTriggerAll(ctx context.Context, client *Client, targetID, label string, wait time.Duration, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	dbs, err := client.ListDatabases(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list databases: %w", err))
	}
	rows := make([]backupAllRow, 0, len(dbs))
	failed := false
	started := map[int]apiclient.BackupHistoryResource{}
	for _, db := range dbs {
		target := targetID
		if target == "" {
			target = db.BackupTargetID
		}
		row := backupAllRow{Name: db.Name, Status: "skipped"}
		switch {
		case db.ProvisionState != "":
			row.Detail = "not set up yet"
		case target == "":
			row.Detail = "no backup target"
		default:
			run, err := client.TriggerBackupLabeled(ctx, db.Name, target, label)
			if err != nil {
				row.Status, row.Detail, failed = "failed", err.Error(), true
			} else {
				row.Status, row.Detail = "started", run.ID
				started[len(rows)] = run
			}
		}
		rows = append(rows, row)
	}
	timedOut := false
	if wait > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i, run := range started {
			wg.Go(func() {
				final, code, err := waitedBackup(client, rows[i].Name, run, wait)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err != nil:
					rows[i].Status, rows[i].Detail, failed = "failed", run.ID+": "+err.Error(), true
				case code == exitDeployTimeout:
					rows[i].Status, timedOut = waitedStatus(final.Status, code), true
				default:
					rows[i].Status, failed = final.Status, failed || code != exitOK
				}
			})
		}
		wg.Wait()
	}
	code := writeResult(stdout, stderr, of, rows, func() {
		for _, r := range rows {
			_, _ = fmt.Fprintf(stdout, "%s: %s (%s)\n", r.Name, r.Status, r.Detail)
		}
	})
	switch {
	case code != exitOK:
	case failed && wait > 0:
		return exitDeployFailed
	case failed:
		return exitCheckFailed
	case timedOut:
		return exitDeployTimeout
	}
	return code
}
