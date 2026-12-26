package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const selftestEngine = "postgres"

// pollSelftest calls check until it reports done or the shared selftest wait runs out.
func pollSelftest(ctx context.Context, lookupEnv func(string) (string, bool), what string, check func(context.Context) (bool, error)) error {
	// ref: 4beab71c4ae3
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(lookupEnv, envSelftestTimeout, selftestTimeoutDefault))
	defer cancel()
	tick := time.NewTicker(envDurationOr(lookupEnv, envSelftestPoll, selftestPollDefault))
	defer tick.Stop()
	for {
		done, err := check(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s did not finish: %w", what, ctx.Err())
		case <-tick.C:
		}
	}
}

// selftestTarget prefers object storage, since restore tests do not run on local targets.
func selftestTarget(targets []apiclient.BackupTargetResource) string {
	for _, t := range targets {
		if !strings.HasPrefix(t.Endpoint, "local://") && !strings.HasPrefix(t.Endpoint, "agent://") {
			return t.ID
		}
	}
	return targets[0].ID
}

func selftestBackupStep(c cliCall, opts selftestOptions) selftestStep {
	return selftestStep{
		id:  "backup",
		fix: opts.prog + " backups readiness",
		run: func(ctx context.Context, r *selftestRun) (string, error) {
			addTarget := opts.prog + " backup-targets create --name NAME --provider PROVIDER --bucket BUCKET --access-key-id ID --secret-access-key KEY"
			targets, err := c.client.ListBackupTargets(ctx)
			if err != nil {
				return "", fmt.Errorf("list backup targets: %w", err)
			}
			if len(targets) == 0 {
				return "", selftestSkip{reason: "no backup target", fix: addTarget}
			}
			if !opts.yes {
				return "", selftestSkip{reason: "creates a temporary database", fix: opts.prog + " doctor selftest --yes"}
			}
			name, err := selftestName()
			if err != nil {
				return "", err
			}
			r.cleanup("delete-database", opts.prog+" databases delete "+name, func(ctx context.Context) error {
				if err := c.client.DeleteDatabaseAndData(ctx, name, true); err != nil && !isNotFound(err) {
					return fmt.Errorf("delete %s: %w", name, err)
				}
				return nil
			})
			if _, err := c.client.CreateDatabase(ctx, apiclient.DatabaseResource{Name: name, Engine: selftestEngine}); err != nil {
				return "", fmt.Errorf("create %s: %w", name, err)
			}
			return runSelftestBackup(ctx, c.client, name, selftestTarget(targets), addTarget, opts.lookupEnv)
		},
	}
}

func runSelftestBackup(ctx context.Context, client *apiclient.Client, name, targetID, addTarget string, lookupEnv func(string) (string, bool)) (string, error) {
	err := pollSelftest(ctx, lookupEnv, "provisioning "+name, func(ctx context.Context) (bool, error) {
		a, err := client.GetDatabaseProvision(ctx, name)
		// No provision record means there is nothing to wait for.
		if isNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if a.Status == "failed" {
			return false, errors.New("provisioning failed")
		}
		return a.Status == "ready", nil
	})
	if err != nil {
		return "", err
	}
	started, err := client.TriggerBackup(ctx, name, targetID)
	if err != nil {
		return "", fmt.Errorf("start backup: %w", err)
	}
	err = pollSelftest(ctx, lookupEnv, "backup of "+name, func(ctx context.Context) (bool, error) {
		rows, err := client.ListBackups(ctx, name, apiclient.ListBackupsOptions{})
		if err != nil {
			return false, err
		}
		for _, h := range rows {
			if h.ID != started.ID {
				continue
			}
			if h.Status == "failed" || h.Status == "canceled" {
				return false, fmt.Errorf("backup %s: %s", h.Status, h.Error)
			}
			return h.Status == statusSucceeded, nil
		}
		return false, nil
	})
	if err != nil {
		return "", err
	}
	test, err := client.StartDatabaseRestoreTest(ctx, name)
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusConflict || apiErr.StatusCode == http.StatusNotImplemented) {
		return "", selftestSkip{reason: "backup succeeded, restore test unavailable: " + apiErr.Message, fix: addTarget}
	}
	if err != nil {
		return "", fmt.Errorf("start restore test: %w", err)
	}
	err = pollSelftest(ctx, lookupEnv, "restore test of "+name, func(ctx context.Context) (bool, error) {
		got, err := client.GetDatabaseRestoreTest(ctx, name)
		if isNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if got.ID != test.ID {
			return false, nil
		}
		if got.Status == "failed" || got.Status == "canceled" {
			return false, fmt.Errorf("restore test %s: %s", got.Status, got.Error)
		}
		return got.Status == "passed", nil
	})
	if err != nil {
		return "", err
	}
	return "backup and restore test passed", nil
}
