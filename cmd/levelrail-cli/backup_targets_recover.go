package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	recoverPlanned   = "planned"
	recoverSucceeded = "succeeded"
	recoverFailed    = "failed"
	recoverRunning   = "still running"
)

// recoverItem is one resource whose newest backup on the target failed.
type recoverItem struct {
	Kind     string `json:"kind"`
	App      string `json:"app_name,omitempty"`
	Name     string `json:"name"`
	FailedAt string `json:"failed_at"`
	Result   string `json:"result"`
	BackupID string `json:"backup_id,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type recoverReport struct {
	TargetID  string        `json:"target_id"`
	DryRun    bool          `json:"dry_run"`
	Items     []recoverItem `json:"items"`
	Unchecked []string      `json:"unchecked,omitempty"`
}

// recoverAttempt is the part of a database, volume or compose backup row that matters here.
type recoverAttempt struct{ id, targetID, status, startedAt string }

type recoverResource struct {
	kind, app, name string
	attempts        func(context.Context) ([]recoverAttempt, error)
	trigger         func(context.Context, string) (recoverAttempt, error)
}

func historyAttempt(b apiclient.BackupHistoryResource) recoverAttempt {
	// ref: 4b17de085fca
	return recoverAttempt{id: b.ID, targetID: b.TargetID, status: b.Status, startedAt: b.StartedAt}
}

func historyAttempts(rows []apiclient.BackupHistoryResource, err error) ([]recoverAttempt, error) {
	out := make([]recoverAttempt, 0, len(rows))
	for _, r := range rows {
		out = append(out, historyAttempt(r))
	}
	return out, err
}

func composeAttempt(r apiclient.ComposeDBBackupRunResource) recoverAttempt {
	return recoverAttempt{id: r.ID, targetID: r.TargetID, status: r.Status, startedAt: r.StartedAt}
}

func databaseRecoverResource(client *Client, name string) recoverResource {
	return recoverResource{
		kind: "database", name: name,
		attempts: func(ctx context.Context) ([]recoverAttempt, error) {
			return historyAttempts(client.ListBackups(ctx, name, apiclient.ListBackupsOptions{Limit: 50}))
		},
		trigger: func(ctx context.Context, target string) (recoverAttempt, error) {
			b, err := client.TriggerBackup(ctx, name, target)
			return historyAttempt(b), err
		},
	}
}

func volumeRecoverResource(client *Client, app, volume string) recoverResource {
	return recoverResource{
		kind: "volume", app: app, name: volume,
		attempts: func(ctx context.Context) ([]recoverAttempt, error) {
			return historyAttempts(client.ListVolumeBackups(ctx, app, volume, apiclient.ListBackupsOptions{Limit: 50}))
		},
		trigger: func(ctx context.Context, target string) (recoverAttempt, error) {
			b, err := client.TriggerVolumeBackup(ctx, app, volume, target)
			return historyAttempt(b), err
		},
	}
}

func composeRecoverResource(client *Client, app, service string) recoverResource {
	return recoverResource{
		kind: "compose database", app: app, name: service,
		attempts: func(ctx context.Context) ([]recoverAttempt, error) {
			runs, err := client.ListComposeDBBackupRuns(ctx, app, service)
			out := make([]recoverAttempt, 0, len(runs))
			for _, r := range runs {
				out = append(out, composeAttempt(r))
			}
			return out, err
		},
		trigger: func(ctx context.Context, target string) (recoverAttempt, error) {
			r, err := client.TriggerComposeDBBackup(ctx, app, service, target)
			return composeAttempt(r), err
		},
	}
}

// recoverResources lists everything that can be backed up; unchecked names what could not be listed.
func recoverResources(ctx context.Context, client *Client) (out []recoverResource, unchecked []string, err error) {
	coverage, err := client.BackupCoverage(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list databases and volumes: %w", err)
	}
	for _, r := range coverage.Resources {
		if r.Kind == "volume" {
			out = append(out, volumeRecoverResource(client, r.AppName, r.Name))
		} else {
			out = append(out, databaseRecoverResource(client, r.Name))
		}
	}
	apps, err := client.ListApps(ctx)
	if err != nil {
		return out, []string{fmt.Sprintf("compose databases: %v", err)}, nil
	}
	for _, a := range apps {
		services, err := client.ListComposeDBServices(ctx, a.Name)
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotImplemented {
			break
		}
		if err != nil {
			unchecked = append(unchecked, fmt.Sprintf("compose databases of %s: %v", a.Name, err))
			continue
		}
		for _, s := range services {
			out = append(out, composeRecoverResource(client, a.Name, s.Service))
		}
	}
	return out, unchecked, nil
}

// newestAttempt is the latest row by start time; RFC3339 UTC strings sort as times.
func newestAttempt(rows []recoverAttempt) (newest recoverAttempt) {
	for _, r := range rows {
		if newest.id == "" || r.startedAt > newest.startedAt {
			newest = r
		}
	}
	return newest
}

func rerunBackup(ctx context.Context, res recoverResource, targetID string, timeout, interval time.Duration, item *recoverItem) {
	started, err := res.trigger(ctx, targetID)
	if err != nil {
		item.Result, item.Reason = recoverFailed, err.Error()
		return
	}
	item.BackupID = started.id
	_, code, err := waitForOperation(ctx, timeout, interval, started,
		func(a recoverAttempt) string { return a.status },
		func(ctx context.Context) (recoverAttempt, bool, error) {
			rows, err := res.attempts(ctx)
			if err != nil {
				return started, false, err
			}
			for _, r := range rows {
				if r.id == started.id {
					return r, true, nil
				}
			}
			return started, false, nil
		})
	switch {
	case err != nil:
		item.Result, item.Reason = recoverFailed, "could not read the result: "+err.Error()
	case code == exitDeployTimeout:
		item.Result = recoverRunning
	case code == exitOK:
		item.Result = recoverSucceeded
	default:
		item.Result = recoverFailed
	}
}

func recoverHistoryCommand(prog string, it recoverItem) string {
	switch it.Kind {
	case "volume":
		return fmt.Sprintf("%s app-volume-backups list %s %s", prog, it.App, it.Name)
	case "compose database":
		return fmt.Sprintf("%s apps backups runs %s %s", prog, it.App, it.Name)
	}
	return fmt.Sprintf("%s backups list %s", prog, it.Name)
}

func runBackupTargetsRecover(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backup-targets recover", backupTargetsRecoverUsage(prog), stdout, stderr, lookupEnv)
	var dryRun bool
	var timeout time.Duration
	c.fs.BoolVar(&dryRun, "dry-run", false, "list what would be backed up and start nothing")
	c.fs.DurationVar(&timeout, "timeout", 30*time.Minute, "how long to wait for each backup")
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	if timeout <= 0 {
		return c.fail(newValidationError("--timeout must be a positive duration"))
	}
	id, ctx := rest[0], context.Background()
	if err := c.client.TestBackupTarget(ctx, id); err != nil {
		return c.fail(fmt.Errorf("backup target %q still fails its test, nothing was started: %w", id, err))
	}
	resources, unchecked, err := recoverResources(ctx, c.client)
	if err != nil {
		return c.fail(err)
	}

	report := recoverReport{TargetID: id, DryRun: dryRun, Items: []recoverItem{}, Unchecked: unchecked}
	var pending []recoverResource
	for _, res := range resources {
		rows, err := res.attempts(ctx)
		if err != nil {
			label := res.name
			if res.app != "" {
				label = res.app + "/" + res.name
			}
			report.Unchecked = append(report.Unchecked, fmt.Sprintf("%s %s: %v", res.kind, label, err))
			continue
		}
		last := newestAttempt(rows)
		if last.targetID != id || last.status != recoverFailed {
			continue
		}
		report.Items = append(report.Items, recoverItem{Kind: res.kind, App: res.app, Name: res.name, FailedAt: last.startedAt, Result: recoverPlanned})
		pending = append(pending, res)
	}
	if !dryRun {
		for i, res := range pending {
			it := &report.Items[i]
			rerunBackup(ctx, res, id, timeout, opWaitPollInterval, it)
			_, _ = fmt.Fprintf(stderr, "%s %s: %s\n", it.Kind, it.Name, it.Result)
		}
	}

	code := c.render(report, func() { printRecoverReport(prog, stdout, report) })
	if code != exitOK {
		return code
	}
	return recoverExitCode(report)
}

func recoverExitCode(report recoverReport) int {
	running := false
	for _, it := range report.Items {
		switch it.Result {
		case recoverFailed:
			return exitDeployFailed
		case recoverRunning:
			running = true
		}
	}
	if running {
		return exitDeployTimeout
	}
	if len(report.Unchecked) > 0 {
		return exitCheckFailed
	}
	return exitOK
}

func printRecoverReport(prog string, out io.Writer, report recoverReport) {
	switch {
	case len(report.Items) > 0:
		tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tRESOURCE\tFAILED AT\tRESULT")
		for _, it := range report.Items {
			name := it.Name
			if it.App != "" {
				name = it.App + "/" + it.Name
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.Kind, name, it.FailedAt, it.Result)
		}
		_ = tw.Flush()
		for _, it := range report.Items {
			if it.Result == recoverFailed || it.Result == recoverRunning {
				if it.Reason != "" {
					_, _ = fmt.Fprintf(out, "%s: %s\n", it.Name, it.Reason)
				}
				_, _ = fmt.Fprintf(out, "check: %s\n", recoverHistoryCommand(prog, it))
			}
		}
	case len(report.Unchecked) == 0:
		_, _ = fmt.Fprintf(out, "nothing to rerun: no newest backup on target %s has failed\n", report.TargetID)
	}
	for _, u := range report.Unchecked {
		_, _ = fmt.Fprintf(out, "not checked: %s\n", u)
	}
	if report.DryRun && len(report.Items) > 0 {
		_, _ = fmt.Fprintf(out, "dry run, nothing started. Run: %s backup-targets recover %s\n", prog, report.TargetID)
	}
}

func backupTargetsRecoverUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets recover <id> [--dry-run] [flags]

Tests the target, then finds every database, app volume and compose database
whose newest backup went to this target and failed, and backs them up again
one at a time. Nothing starts when the test fails. Nothing is deleted or
replaced. Exit 0 all succeeded, 1 something could not be checked, 5 a backup
failed, 6 a backup was still running at the timeout.

Flags:
  --dry-run                list what would be backed up and start nothing
  --timeout duration       how long to wait for each backup (default 30m)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
