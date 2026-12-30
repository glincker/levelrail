package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const rehydratePollEnv = "APP_REHYDRATE_POLL_INTERVAL"

// runControlPlane dispatches "control-plane rehydrate plan|run|status".
func runControlPlane(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, controlPlaneUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "rehydrate":
	case "gameday":
		return runGameDay(prog, args[1:], stdout, stderr, lookupEnv)
	case "runbook":
		return runDRRunbook(prog, args[1:], stdout, stderr, lookupEnv)
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, controlPlaneUsage(prog))
		return exitOK
	default:
		_, _ = fmt.Fprint(stderr, controlPlaneUsage(prog))
		return exitUsage
	}
	if len(args) < 2 {
		_, _ = fmt.Fprint(stderr, controlPlaneUsage(prog))
		return exitUsage
	}
	switch args[1] {
	case "plan":
		return runRehydratePlan(prog, args[2:], stdout, stderr, lookupEnv)
	case "run":
		return runRehydrateRun(prog, args[2:], stdout, stderr, lookupEnv)
	case "status":
		return runRehydrateStatus(prog, args[2:], stdout, stderr, lookupEnv)
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, controlPlaneUsage(prog))
		return exitOK
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown control-plane rehydrate subcommand %q\n\n", prog, args[1])
		_, _ = fmt.Fprint(stderr, controlPlaneUsage(prog))
		return exitUsage
	}
}

func controlPlaneUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s control-plane rehydrate plan [flags]     dry run: which databases and volumes would be restored, and from which backup
  %[1]s control-plane rehydrate run --yes        restore them, with a per-resource result and a DR report
  %[1]s control-plane rehydrate run --only-failed --yes  retry only what the last run failed or blocked
  %[1]s control-plane rehydrate run --only-failed --item <id> --yes  retry only the named rows
  %[1]s control-plane rehydrate run --cancel     start no further restore; the running ones finish
  %[1]s control-plane rehydrate status [flags]   the live or last DR report
  %[1]s control-plane gameday [--last | --history N] [flags]  timed run of preflight, restore drill and rehydrate plan against the RPO and RTO targets
  %[1]s control-plane runbook [flags]            a markdown recovery runbook built from this install's data

Run these after the control plane itself is restored. A run overwrites live
databases and volumes, so it needs --yes. Backups older than
APP_REHYDRATE_MAX_BACKUP_AGE block their resource unless --allow-stale is set.
--skip <ids> leaves rows out. A volume that already holds files is blocked until
--overwrite <ids|all> names it. Row ids are database/<name> and volume/<app>/<volume>.
A run asks for your password (and authenticator code); agents cannot run one.
gameday flags: --last shows the stored report and --history N the last N runs, both
without running anything; the common flags
(--token, --api-url, --profile, --json, --output, --query) apply to every subcommand.
All subcommands need a root-scoped token.
`, prog)
}

func rehydrateFlags(prog, label string, stderr io.Writer) (*flag.FlagSet, apiFlagPtrs) {
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "control-plane rehydrate "+label, "print the report as JSON to stdout and nothing else", stderr)
	return fs, apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}
}

func runRehydratePlan(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, ptrs := rehydrateFlags(prog, "plan", stderr)
	allowStale := fs.Bool("allow-stale", false, "plan restores from backups older than the age limit instead of blocking them")
	skip := fs.String("skip", "", "comma separated row ids to leave out")
	overwrite := fs.String("overwrite", "", "comma separated volume row ids, or all, that may be replaced although they hold files")
	client, jsonOut, of, code, ok := drClient(prog, fs, args, ptrs, stderr, lookupEnv)
	if !ok {
		return code
	}
	rep, err := client.PlanRehydrate(context.Background(), apiclient.RehydrateRequest{AllowStale: *allowStale, Skip: rehydrateIDs(*skip), Overwrite: rehydrateIDs(*overwrite)})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan rehydrate: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printRehydrateReport(stdout, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if rep.Summary.Blocked > 0 {
		return exitCheckFailed
	}
	return exitOK
}

func runRehydrateRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, ptrs := rehydrateFlags(prog, "run", stderr)
	yes := fs.Bool("yes", false, "confirm that live databases and volumes may be overwritten")
	allowStale := fs.Bool("allow-stale", false, "restore from backups older than the age limit instead of blocking them")
	noWait := fs.Bool("no-wait", false, "return as soon as the run has started")
	onlyFailed := fs.Bool("only-failed", false, "retry only what the last run failed or blocked")
	skip := fs.String("skip", "", "comma separated row ids to leave out")
	overwrite := fs.String("overwrite", "", "comma separated volume row ids, or all, that may be replaced although they hold files")
	items := fs.String("item", "", "with --only-failed, comma separated row ids to retry")
	cancel := fs.Bool("cancel", false, "stop the running recovery from starting further restores")
	client, jsonOut, of, code, ok := drClient(prog, fs, args, ptrs, stderr, lookupEnv)
	if !ok {
		return code
	}
	if *cancel {
		rep, err := client.CancelRehydrate(context.Background())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel rehydrate: %w", err))
		}
		return writeResult(stdout, stderr, of, rep, func() { printRehydrateReport(stdout, rep) })
	}
	if !*yes {
		return reportError(stdout, stderr, jsonOut, newValidationError("run overwrites live databases and volumes: review %s control-plane rehydrate plan, then pass --yes", prog))
	}
	ctx := context.Background()
	req := apiclient.RehydrateRequest{AllowStale: *allowStale, OnlyFailed: *onlyFailed, Items: rehydrateIDs(*items), Skip: rehydrateIDs(*skip), Overwrite: rehydrateIDs(*overwrite)}
	rep, err := client.RunRehydrate(ctx, req)
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "step_up_required" {
		rep, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.RehydrateReport, error) {
			req.StepUp = p
			return client.RunRehydrate(ctx, req)
		})
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start rehydrate: %w", err))
	}
	if !*noWait {
		rep, err = waitRehydrate(ctx, client, lookupEnv)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printRehydrateReport(stdout, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if rep.State == "failed" || rep.State == "partial" {
		stale := ""
		if *allowStale {
			stale = " --allow-stale"
		}
		_, _ = fmt.Fprintf(stderr, "retry only what failed: %s control-plane rehydrate run --only-failed%s --yes\n", prog, stale)
		return exitCheckFailed
	}
	return exitOK
}

func runRehydrateStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, ptrs := rehydrateFlags(prog, "status", stderr)
	client, jsonOut, of, code, ok := drClient(prog, fs, args, ptrs, stderr, lookupEnv)
	if !ok {
		return code
	}
	rep, err := client.GetRehydrateReport(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get rehydrate report: %w", err))
	}
	return writeResult(stdout, stderr, of, rep, func() { printRehydrateReport(stdout, rep) })
}

func rehydrateIDs(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' })
}

func waitRehydrate(ctx context.Context, client *Client, lookupEnv func(string) (string, bool)) (apiclient.RehydrateReport, error) {
	interval := 2 * time.Second
	if v, ok := lookupEnv(rehydratePollEnv); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			interval = d
		}
	}
	for {
		select {
		case <-ctx.Done():
			return apiclient.RehydrateReport{}, ctx.Err()
		case <-time.After(interval):
		}
		rep, err := client.GetRehydrateReport(ctx)
		if err != nil {
			return apiclient.RehydrateReport{}, fmt.Errorf("get rehydrate report: %w", err)
		}
		if rep.State != "running" {
			return rep, nil
		}
	}
}

func printRehydrateReport(out io.Writer, rep apiclient.RehydrateReport) {
	_, _ = fmt.Fprintf(out, "%s report %s: %s\n", rep.Mode, rep.ID, rep.State)
	if len(rep.Items) == 0 {
		_, _ = fmt.Fprintln(out, "no databases or app volumes to restore")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tSTATUS\tBACKUP AGE\tDETAIL")
	for _, it := range rep.Items {
		age, detail := "-", it.Reason
		if it.Backup != nil {
			age = (time.Duration(it.Backup.AgeSeconds) * time.Second).String()
		}
		if it.Error != "" {
			detail = it.Error
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, it.Status, age, detail)
	}
	_ = tw.Flush()
	for _, h := range rep.Held {
		if !h.Released {
			_, _ = fmt.Fprintf(out, "app %s is still stopped: %s\n", h.App, h.Reason)
		}
	}
	s := rep.Summary
	_, _ = fmt.Fprintf(out, "restorable %d, succeeded %d, failed %d, blocked %d, skipped %d, oldest backup used %s\n",
		s.Restorable, s.Succeeded, s.Failed, s.Blocked, s.Skipped, (time.Duration(s.WorstBackupAgeSeconds) * time.Second).String())
	if s.EstimateSeconds > 0 {
		_, _ = fmt.Fprintf(out, "estimated restore time %s (from the speed of past restore drills)\n", (time.Duration(s.EstimateSeconds) * time.Second).String())
	}
	printRehydrateOutcome(out, rep.Outcome)
}

func printRehydrateOutcome(out io.Writer, o *apiclient.RehydrateOutcome) {
	if o == nil {
		return
	}
	heading := "what came back"
	if !o.Final {
		heading = "what came back so far"
	}
	_, _ = fmt.Fprintf(out, "\n%s: recovered %d, not recovered %d, no backup %d, unknown %d, nothing to recover %d\n",
		heading, o.Recovered, o.NotRecovered, o.NoBackup, o.Unknown, o.NoData)
	for _, it := range o.Items {
		switch {
		case it.Result == "recovered" && it.DataAsOf != nil:
			_, _ = fmt.Fprintf(out, "  recovered      %s, data as of %s (later changes are not in it)\n", it.ID, it.DataAsOf.UTC().Format(time.RFC3339))
		case it.Result == "recovered":
			_, _ = fmt.Fprintf(out, "  recovered      %s, backup time not recorded\n", it.ID)
		case it.Result != "nothing_to_recover":
			_, _ = fmt.Fprintf(out, "  %-13s  %s (%s)\n", strings.ReplaceAll(it.Result, "_", " "), it.ID, strings.ReplaceAll(it.Reason, "_", " "))
		}
	}
	if o.Recovered > 0 {
		_, _ = fmt.Fprintln(out, "recovered means the restore finished without error; the contents were not checked")
	}
}
